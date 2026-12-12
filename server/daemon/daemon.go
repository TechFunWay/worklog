package daemon

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func Start(configPath string, openBrowser ...bool) error {
	cfg, err := Load(configPath)
	if err != nil {
		return err
	}
	if Healthy(cfg) {
		fmt.Printf("工记已在运行：%s\n", URL(cfg))
		if len(openBrowser) > 0 && openBrowser[0] {
			_ = OpenBrowser(cfg)
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if pid, err := readPID(PIDPath(cfg)); err == nil && pid > 0 && processRunning(pid) && processMatches(pid, exe) {
		fmt.Printf("工记进程已在运行（PID %d），等待健康检查…\n", pid)
		if waitForHealthy(cfg, cfg.StartTimeout()) {
			fmt.Printf("工记已运行：%s\n", URL(cfg))
			if len(openBrowser) > 0 && openBrowser[0] {
				_ = OpenBrowser(cfg)
			}
			return nil
		}
		return fmt.Errorf("工记进程已在运行（PID %d），但健康检查超时，请查看日志：%s", pid, LogPath(cfg))
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "logs"), 0755); err != nil {
		return err
	}
	logPath := LogPath(cfg)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("打开日志文件失败：%w", err)
	}
	defer logFile.Close()
	cmd := exec.Command(exe, cfg.Args()...)
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureBackground(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("后台启动失败：%w", err)
	}
	pidPath := PIDPath(cfg)
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(cmd.Process.Pid)), 0600); err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	if waitForHealthy(cfg, cfg.StartTimeout()) {
		fmt.Printf("工记已后台启动。\n访问地址：%s\nPID：%d\n日志：%s\n", URL(cfg), cmd.Process.Pid, logPath)
		if len(openBrowser) > 0 && openBrowser[0] {
			_ = OpenBrowser(cfg)
		}
		return nil
	}
	_ = cmd.Process.Kill()
	_ = os.Remove(pidPath)
	return fmt.Errorf("启动后健康检查超时，请查看日志：%s", logPath)
}

// waitForHealthy 在超时内轮询健康接口。启动等待与“进程已存在但仍在迁移”
// 共用同一逻辑，默认超时由 Config.StartTimeout 统一控制。
func waitForHealthy(cfg Config, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = DefaultStartTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		if Healthy(cfg) {
			return true
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}
		interval := 250 * time.Millisecond
		if remaining < interval {
			interval = remaining
		}
		time.Sleep(interval)
	}
}

func Stop(configPath string) error {
	cfg, err := Load(configPath)
	if err != nil {
		return err
	}
	pid, err := readPID(PIDPath(cfg))
	if err != nil || pid <= 0 {
		if Healthy(cfg) {
			return fmt.Errorf("服务仍在运行，但 PID 文件缺失；请先手动结束占用 %d 端口的进程", cfg.Port)
		}
		fmt.Println("工记当前未运行。")
		return nil
	}
	if !processRunning(pid) && !Healthy(cfg) {
		_ = os.Remove(PIDPath(cfg))
		fmt.Println("工记当前未运行。")
		return nil
	}
	exe, _ := os.Executable()
	if !processMatches(pid, exe) {
		_ = os.Remove(PIDPath(cfg))
		if Healthy(cfg) {
			return fmt.Errorf("PID 文件已过期，未终止无关进程；请手动结束占用 %d 端口的进程", cfg.Port)
		}
		fmt.Println("工记当前未运行（已清理过期 PID 文件）。")
		return nil
	}
	if err := terminateProcess(pid); err != nil {
		return fmt.Errorf("停止进程失败：%w", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !processRunning(pid) && !Healthy(cfg) {
			_ = os.Remove(PIDPath(cfg))
			fmt.Println("工记已停止。")
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = forceKill(pid)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processRunning(pid) && !Healthy(cfg) {
			_ = os.Remove(PIDPath(cfg))
			fmt.Println("工记已强制停止。")
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("强制停止后服务仍在运行，请检查 PID %d 与端口 %d", pid, cfg.Port)
}

func Status(configPath string) error {
	cfg, err := Load(configPath)
	if err != nil {
		return err
	}
	running := Healthy(cfg)
	state := "已停止"
	if running {
		state = "运行中"
	}
	fmt.Printf("工记：%s\n", state)
	fmt.Printf("访问地址：%s\n", URL(cfg))
	fmt.Printf("监听地址：%s:%d\n", cfg.Host, cfg.Port)
	fmt.Printf("数据目录：%s\n", cfg.DataDir)
	fmt.Printf("日志文件：%s\n", LogPath(cfg))
	if pid, err := readPID(PIDPath(cfg)); err == nil && pid > 0 {
		fmt.Printf("PID：%d\n", pid)
	}
	return nil
}

func Restart(configPath string) error {
	if err := Stop(configPath); err != nil {
		return err
	}
	return Start(configPath)
}

func Healthy(cfg Config) bool {
	client := http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Get(URL(cfg) + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return false
	}
	return payload.Code == 0 && payload.Data.Status == "ok"
}

func URL(cfg Config) string {
	host := displayHost(cfg.Host)
	return "http://" + net.JoinHostPort(host, strconv.Itoa(cfg.Port))
}

func displayHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" || host == "0.0.0.0" || host == "::" {
		return "127.0.0.1"
	}
	return host
}

func PIDPath(cfg Config) string { return filepath.Join(cfg.DataDir, "worklog.pid") }
func LogPath(cfg Config) string { return filepath.Join(cfg.DataDir, "logs", "service.log") }

func readPID(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(data)))
}

func processMatches(pid int, exe string) bool {
	got := processExecutable(pid)
	return sameExecutable(got, exe)
}

// sameExecutable 只接受同一个可执行文件：先比较文件身份与绝对/真实路径，
// 最后才在不带路径的 comm 场景下做完整 basename 相等比较。
// 不能使用 strings.Contains，否则 /tmp/not-worklog 会被误判成 worklog。
func sameExecutable(got, want string) bool {
	got = strings.TrimSpace(got)
	want = strings.TrimSpace(want)
	if got == "" || want == "" {
		return false
	}
	if got == want {
		return true
	}
	if gotInfo, err := os.Stat(got); err == nil {
		if wantInfo, err := os.Stat(want); err == nil && os.SameFile(gotInfo, wantInfo) {
			return true
		}
	}
	gotAbs, gotErr := filepath.Abs(got)
	wantAbs, wantErr := filepath.Abs(want)
	if gotErr == nil && wantErr == nil {
		if gotAbs == wantAbs || (runtime.GOOS == "windows" && strings.EqualFold(gotAbs, wantAbs)) {
			return true
		}
		if gotReal, err := filepath.EvalSymlinks(gotAbs); err == nil {
			if wantReal, err := filepath.EvalSymlinks(wantAbs); err == nil {
				if gotReal == wantReal || (runtime.GOOS == "windows" && strings.EqualFold(gotReal, wantReal)) {
					return true
				}
			}
		}
	}
	if !strings.ContainsAny(got, `/\`) {
		return got == filepath.Base(want)
	}
	return false
}

func OpenBrowser(cfg Config) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", URL(cfg))
	case "darwin":
		cmd = exec.Command("open", URL(cfg))
	default:
		cmd = exec.Command("xdg-open", URL(cfg))
	}
	return cmd.Start()
}
