package server

import (
	"net/http"
	"testing"

	"smallgo/server/database"
)

// 用户管理顶部的四张统计卡片必须按全库统计，不能受搜索词或分页影响；
// 统计接口也只允许管理员访问。
func TestUserStatsAreGlobalAndAdminOnly(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	adminToken := registerUser(t, r, "admin", "secret123")
	registerUser(t, r, "bob", "secret123")
	carolToken := registerUser(t, r, "carol", "secret123")

	if err := db.Model(&database.User{}).Where("username = ?", "bob").Update("status", 0).Error; err != nil {
		t.Fatalf("disable bob: %v", err)
	}

	for _, query := range []string{"", "?search=admin&page=2&pageSize=1"} {
		w := doJSON(r, http.MethodGet, "/api/users/stats"+query, adminToken, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/users/stats%s = %d: %s", query, w.Code, w.Body.String())
		}
		data := decode(t, w)["data"].(map[string]interface{})
		want := map[string]float64{"total": 3, "admins": 1, "active": 2, "disabled": 1}
		for key, expected := range want {
			if got := data[key].(float64); got != expected {
				t.Fatalf("stats%s %s = %v, want %v", query, key, got, expected)
			}
		}
	}

	if got := doJSON(r, http.MethodGet, "/api/users/stats", carolToken, nil).Code; got != http.StatusForbidden {
		t.Fatalf("normal user GET /api/users/stats = %d, want 403", got)
	}
	if got := doJSON(r, http.MethodGet, "/api/users/stats", "", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous GET /api/users/stats = %d, want 401", got)
	}

	// 角色与状态改动后，下一次请求立刻反映新的全库数字。
	if err := db.Model(&database.User{}).Where("username = ?", "carol").Updates(map[string]interface{}{"role": "admin", "status": 0}).Error; err != nil {
		t.Fatalf("update carol: %v", err)
	}
	w := doJSON(r, http.MethodGet, "/api/users/stats", adminToken, nil)
	data := decode(t, w)["data"].(map[string]interface{})
	for key, expected := range map[string]float64{"total": 3, "admins": 2, "active": 1, "disabled": 2} {
		if got := data[key].(float64); got != expected {
			t.Fatalf("updated stats %s = %v, want %v", key, got, expected)
		}
	}
}
