package server

import (
	"net"
	"testing"

	"smallgo/server/config"
)

// TestListenHostBinding 锁死 2026-12-12 新增的 -host / HOST：
// 默认空值必须仍然绑到所有网卡（与历史 ":"+port 行为完全一致），
// 显式指定 127.0.0.1 时只绑回环，不能因为加了参数就改变既有部署形态。
func TestListenHostBinding(t *testing.T) {
	cases := []struct {
		name string
		host string
		// 期望的是语义而不是字面 IP：Go 在双栈下会把 0.0.0.0 报成 ::（未指定地址），
		// 所以用 IsUnspecified / IsLoopback 判定，不能拿字符串比。
		wantUnspecified bool
		wantIP          string
	}{
		{name: "默认空值绑所有网卡", host: "", wantUnspecified: true},
		{name: "显式 0.0.0.0 绑所有网卡", host: "0.0.0.0", wantUnspecified: true},
		{name: "显式回环只绑本机", host: "127.0.0.1", wantIP: "127.0.0.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Host: tc.host, Port: 0}
			listeners, err := listen(cfg)
			if err != nil {
				t.Fatalf("listen 失败：%v", err)
			}
			defer func() {
				for _, l := range listeners {
					_ = l.Listener.Close()
				}
			}()
			if len(listeners) == 0 {
				t.Fatal("没有返回监听器")
			}
			addr, ok := listeners[0].Listener.Addr().(*net.TCPAddr)
			if !ok {
				t.Fatalf("监听地址不是 TCP：%T", listeners[0].Listener.Addr())
			}
			if tc.wantUnspecified {
				if !addr.IP.IsUnspecified() {
					t.Fatalf("Host=%q 期望绑到所有网卡（未指定地址），实际 %s", tc.host, addr.IP)
				}
			} else {
				if !addr.IP.Equal(net.ParseIP(tc.wantIP)) {
					t.Fatalf("Host=%q 期望绑到 %s，实际 %s", tc.host, tc.wantIP, addr.IP)
				}
				if !addr.IP.IsLoopback() {
					t.Fatalf("Host=%q 期望只绑回环，实际 %s", tc.host, addr.IP)
				}
			}
			if addr.Port == 0 {
				t.Fatal("端口没有分配")
			}
		})
	}
}
