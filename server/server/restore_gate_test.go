package server

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRestoreWriteGateBlocksWritesButAllowsReadsAndExcludedPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gate := &restoreWriteGate{}
	r := gin.New()
	r.Use(gate.middleware())
	r.GET("/read", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.POST("/write", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.GET("/api/realtime", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.POST("/api/realtime", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.POST("/api/worklog/import/db", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	if err := gate.begin(); err != nil {
		t.Fatal(err)
	}
	defer gate.end()

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/read", http.StatusNoContent},
		{http.MethodGet, "/api/realtime", http.StatusNoContent},
		{http.MethodPost, "/api/realtime", http.StatusNoContent},
		{http.MethodPost, "/api/worklog/import/db", http.StatusNoContent},
		{http.MethodPost, "/write", http.StatusServiceUnavailable},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s %s during restore = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestRestoreWriteGateWaitsForInflightWriteBeforeOpening(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gate := &restoreWriteGate{}
	entered := make(chan struct{})
	release := make(chan struct{})
	r := gin.New()
	r.Use(gate.middleware())
	r.POST("/write", func(c *gin.Context) {
		close(entered)
		<-release
		c.Status(http.StatusNoContent)
	})

	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/write", nil))
	}()
	<-entered

	beginDone := make(chan error, 1)
	go func() { beginDone <- gate.begin() }()
	waitForRestoreGateActive(t, gate)

	// 门禁已关闭后，新写请求必须立即失败，不能进入处理器。
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/write", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("new write during restore = %d, want 503", w.Code)
	}

	close(release)
	<-writeDone
	if err := <-beginDone; err != nil {
		t.Fatalf("begin restore: %v", err)
	}
	if err := gate.begin(); err == nil {
		t.Fatal("second begin succeeded while restore gate active")
	}
	gate.end()
}

func TestHealthReturnsServiceUnavailableWhenDatabaseClosed(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}

	w := doJSON(r, http.MethodGet, "/api/health", "", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("health with closed database = %d, want 503; body=%s", w.Code, w.Body.String())
	}
}

func waitForRestoreGateActive(t *testing.T, gate *restoreWriteGate) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		gate.mu.Lock()
		active := gate.active
		gate.mu.Unlock()
		if active {
			return
		}
		runtime.Gosched()
	}
	t.Fatal("restore gate did not become active")
}
