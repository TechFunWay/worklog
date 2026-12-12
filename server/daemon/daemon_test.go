package daemon

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfigRoundTripAndArgs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worklog.config.json")
	cfg := Config{
		Host: "0.0.0.0", Port: 8909, DataDir: filepath.Join(dir, "data"),
		WebDir: filepath.Join(dir, "www"), UploadDir: filepath.Join(dir, "uploads"),
		LogMode: "release", LogConsole: false, RateLimit: 20, CORSOrigin: "*",
		LogRetentionDays: 30, DisableStats: true, StartTimeoutSeconds: 90,
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, loaded) {
		t.Fatalf("config mismatch: %#v != %#v", cfg, loaded)
	}
	args := strings.Join(loaded.Args(), " ")
	for _, want := range []string{"-host 0.0.0.0", "-port 8909", "-data-dir " + cfg.DataDir, "-web-dir " + cfg.WebDir, "-disable-stats"} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q: %s", want, args)
		}
	}
}

func TestConfigValidatePort(t *testing.T) {
	for _, port := range []int{0, -1, 65536} {
		cfg := Config{Port: port, DataDir: "data", WebDir: "www"}
		if err := cfg.Validate(); err == nil {
			t.Errorf("port %d should fail", port)
		}
	}
	cfg := Config{Port: 8909, DataDir: "data", WebDir: "www"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestURLAndDisplayHost(t *testing.T) {
	cases := []struct {
		host string
		want string
	}{
		{"0.0.0.0", "http://127.0.0.1:8909"},
		{"", "http://127.0.0.1:8909"},
		{"127.0.0.1", "http://127.0.0.1:8909"},
		{"192.0.2.10", "http://192.0.2.10:8909"},
	}
	for _, tc := range cases {
		cfg := Config{Host: tc.host, Port: 8909}
		if got := URL(cfg); got != tc.want {
			t.Errorf("URL(%q)=%q want %q", tc.host, got, tc.want)
		}
	}
}

func TestProcessMatchesCurrentExecutable(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !processMatches(os.Getpid(), exe) {
		t.Fatal("current process should match its executable")
	}
	if processMatches(999999, exe) {
		t.Fatal("invalid pid should not match")
	}
	lookalike := filepath.Join(t.TempDir(), strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe)))
	if processMatches(os.Getpid(), lookalike) {
		t.Fatalf("substring lookalike %q must not match %q", lookalike, exe)
	}
}

func TestStopDoesNotKillStalePIDProcess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// 文件名故意包含当前可执行文件 basename：旧的 strings.Contains 实现会误判。
	copyPath := filepath.Join(dir, "stale-"+filepath.Base(exe))
	if err := os.WriteFile(copyPath, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(copyPath, "-test.run=TestDaemonHelperProcess")
	cmd.Env = append(os.Environ(), "GO_WANT_DAEMON_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	cfg := Config{Host: "127.0.0.1", Port: 1, DataDir: dir, WebDir: dir}
	configPath := filepath.Join(dir, "worklog.config.json")
	if err := Save(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(PIDPath(cfg), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Stop(configPath); err != nil {
		t.Fatal(err)
	}
	if !processRunning(cmd.Process.Pid) {
		t.Fatal("stale PID pointed at an unrelated process which was terminated")
	}
	if _, err := os.Stat(PIDPath(cfg)); !os.IsNotExist(err) {
		t.Fatalf("stale PID file should be removed, stat err=%v", err)
	}
}

func TestDaemonHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_DAEMON_HELPER") != "1" {
		return
	}
	time.Sleep(time.Minute)
	os.Exit(0)
}

func TestPromptIntAndBool(t *testing.T) {
	reader := strings.NewReader("0\n70000\n1234\n")
	if got := promptInt(readerFor(reader), "端口", 8909); got != 1234 {
		t.Fatalf("promptInt=%d", got)
	}
	boolReader := strings.NewReader("maybe\nn\n")
	if promptBool(readerFor(boolReader), "是否", true) {
		t.Fatal("promptBool should be false")
	}
}

func TestHealthyRequiresSuccessfulPayload(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"ok", http.StatusOK, `{"code":0,"data":{"status":"ok"}}`, true},
		{"http error", http.StatusServiceUnavailable, `{"code":0,"data":{"status":"ok"}}`, false},
		{"api error", http.StatusOK, `{"code":1,"data":{"status":"ok"}}`, false},
		{"not ready", http.StatusOK, `{"code":0,"data":{"status":"starting"}}`, false},
		{"invalid json", http.StatusOK, `ok`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			cfg := Config{Host: "127.0.0.1", Port: server.Listener.Addr().(*net.TCPAddr).Port}
			if got := Healthy(cfg); got != tc.want {
				t.Fatalf("Healthy=%v want %v", got, tc.want)
			}
		})
	}
}

func TestConfigStartTimeout(t *testing.T) {
	if got := (Config{}).StartTimeout(); got != 60*time.Second {
		t.Fatalf("default StartTimeout=%v want 60s", got)
	}
	if got := (Config{StartTimeoutSeconds: 90}).StartTimeout(); got != 90*time.Second {
		t.Fatalf("custom StartTimeout=%v want 90s", got)
	}
	if err := (Config{StartTimeoutSeconds: -1}).Validate(); err == nil {
		t.Fatal("negative start timeout should fail validation")
	}
}

func TestLoadLegacyConfigUsesDefaultStartTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worklog.config.json")
	data := `{"host":"127.0.0.1","port":8909,"data_dir":"data","web_dir":"www"}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.StartTimeout(); got != DefaultStartTimeout {
		t.Fatalf("legacy config StartTimeout=%v want %v", got, DefaultStartTimeout)
	}
}

func TestWaitForHealthyAllowsSlowStartup(t *testing.T) {
	var ready atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"status":"ok"}}`))
	}))
	defer server.Close()
	cfg := Config{Host: "127.0.0.1", Port: server.Listener.Addr().(*net.TCPAddr).Port}
	go func() {
		time.Sleep(100 * time.Millisecond)
		ready.Store(true)
	}()
	if !waitForHealthy(cfg, 2*time.Second) {
		t.Fatal("slow-starting service should become healthy before timeout")
	}
}

func TestWaitForHealthyTimesOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	cfg := Config{Host: "127.0.0.1", Port: server.Listener.Addr().(*net.TCPAddr).Port}
	if waitForHealthy(cfg, 20*time.Millisecond) {
		t.Fatal("unhealthy service should time out")
	}
}

func readerFor(r *strings.Reader) *bufio.Reader { return bufio.NewReader(r) }
