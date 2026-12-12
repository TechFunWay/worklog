package server

import (
	"net/http"
	"strings"
	"testing"
)

// TestLoginDisabledAccountMessage 锁死 2026-12-12 的改动：
// 被禁用账号只有在密码验证通过时才给出「已被禁用」的可行动提示，
// 密码错误仍然只返回通用错误，避免变成账号存在性探针。
func TestLoginDisabledAccountMessage(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	registerUser(t, r, "owner01", "secret123")
	registerUser(t, r, "victim01", "secret123")
	if err := db.Exec("UPDATE users SET status = 0 WHERE username = ?", "victim01").Error; err != nil {
		t.Fatal(err)
	}

	// 1) 禁用 + 正确密码：必须是 401，且文案能告诉用户「找管理员」而不是「改密码」
	w := doJSON(r, http.MethodPost, "/api/auth/login", "", map[string]string{"username": "victim01", "password": "secret123"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("disabled+正确密码 status = %d, want 401", w.Code)
	}
	body := decode(t, w)
	msg, _ := body["message"].(string)
	if !strings.Contains(msg, "已被禁用") {
		t.Fatalf("禁用账号提示应为可行动文案，实际 %q", msg)
	}

	// 2) 禁用 + 错误密码：必须与「不存在的账号」完全一致，不泄露任何额外信息
	wWrong := doJSON(r, http.MethodPost, "/api/auth/login", "", map[string]string{"username": "victim01", "password": "nope"})
	wGhost := doJSON(r, http.MethodPost, "/api/auth/login", "", map[string]string{"username": "nobody-at-all", "password": "nope"})
	if wWrong.Code != http.StatusUnauthorized || wGhost.Code != http.StatusUnauthorized {
		t.Fatalf("错误密码应统一 401：%d / %d", wWrong.Code, wGhost.Code)
	}
	msgWrong, _ := decode(t, wWrong)["message"].(string)
	msgGhost, _ := decode(t, wGhost)["message"].(string)
	if msgWrong != msgGhost || strings.Contains(msgWrong, "禁用") {
		t.Fatalf("错误密码不得泄露禁用状态：victim=%q ghost=%q", msgWrong, msgGhost)
	}

	// 3) 恢复启用后可以正常登录（提示不是永久封禁）
	if err := db.Exec("UPDATE users SET status = 1 WHERE username = ?", "victim01").Error; err != nil {
		t.Fatal(err)
	}
	w = doJSON(r, http.MethodPost, "/api/auth/login", "", map[string]string{"username": "victim01", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("启用后应能登录，实际 %d %s", w.Code, w.Body.String())
	}
}
