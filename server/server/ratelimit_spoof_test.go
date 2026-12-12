package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"smallgo/server/config"
)

// TestRateLimitIgnoresSpoofedForwardedFor 锁死 2026-12-12 的安全修复：
// gin 默认把所有来源当可信代理，客户端随便伪造 X-Forwarded-For 就能让限流按
// 「新 IP」重新计数，登录接口因此可被无限爆破。NewRouter 收紧可信代理后，
// TCP 直连必须只按真实连接地址计数，换什么头都照样被限流。
func TestRateLimitIgnoresSpoofedForwardedFor(t *testing.T) {
	r := NewRouter(config.Config{RateLimit: 3, CORSOrigin: "*"}, nil, "test-secret")

	do := func(forwardedFor string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/configs/public", nil)
		if forwardedFor != "" {
			req.Header.Set("X-Forwarded-For", forwardedFor)
			req.Header.Set("X-Real-IP", forwardedFor)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	// 前 3 次正常请求打满窗口（httptest 的 RemoteAddr 固定为 192.0.2.1:1234）
	for i := 0; i < 3; i++ {
		if code := do(""); code == http.StatusTooManyRequests {
			t.Fatalf("第 %d 次就被限流，说明窗口比配置小", i+1)
		}
	}

	// 之后哪怕每次换一个伪造来源，也必须继续 429：桶只能按真实连接地址记
	for i := 0; i < 5; i++ {
		spoof := "203.0.113." + string(rune('0'+i+1))
		if code := do(spoof); code != http.StatusTooManyRequests {
			t.Fatalf("伪造 X-Forwarded-For=%s 后第 %d 次未被限流（code=%d），限流可被绕过", spoof, i+1, code)
		}
	}
}
