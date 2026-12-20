package server

import (
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"smallgo/server/database"
	"smallgo/server/user"

	"gorm.io/gorm"
)

func findUserInResponse(t *testing.T, data map[string]interface{}, username string) map[string]interface{} {
	t.Helper()
	items, _ := data["items"].([]interface{})
	for _, it := range items {
		row, _ := it.(map[string]interface{})
		if row["username"] == username {
			return row
		}
	}
	t.Fatalf("user %q not found in list response: %v", username, data)
	return nil
}

func userRowByUsername(t *testing.T, db *gorm.DB, username string) database.User {
	t.Helper()
	var u database.User
	if err := db.Where("username = ?", username).First(&u).Error; err != nil {
		t.Fatalf("load user %q: %v", username, err)
	}
	return u
}

// 第一次注册的账号是超级管理员；超级管理员可以在后台直接添加管理员，
// 普通管理员和普通用户的角色边界保持不变。
func TestFirstRegisteredUserIsSuperAdminAndCanAddAdmin(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	superToken := registerUser(t, r, "boss", "secret123")

	me := decode(t, doJSON(r, http.MethodGet, "/api/auth/me", superToken, nil))
	if role := me["data"].(map[string]interface{})["role"]; role != "super_admin" {
		t.Fatalf("/api/auth/me role = %v, want super_admin", role)
	}

	registerUser(t, r, "worker1", "secret123")
	w := doJSON(r, http.MethodGet, "/api/users?page=1&pageSize=20", superToken, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/users = %d", w.Code)
	}
	list := decode(t, w)["data"].(map[string]interface{})
	boss := findUserInResponse(t, list, "boss")
	if boss["role"] != "super_admin" || boss["is_super_admin"] != true {
		t.Fatalf("boss should be flagged super admin: %v", boss)
	}
	worker := findUserInResponse(t, list, "worker1")
	if worker["role"] != "user" || worker["is_super_admin"] != false {
		t.Fatalf("second registrant should stay normal user: %v", worker)
	}

	// 超级管理员直接添加管理员账号
	w = doJSON(r, http.MethodPost, "/api/users", superToken, map[string]string{
		"username": "manager", "password": "secret123",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("super admin create admin = %d: %s", w.Code, w.Body.String())
	}
	created := decode(t, w)["data"].(map[string]interface{})
	if created["role"] != "admin" {
		t.Fatalf("created role = %v, want admin", created["role"])
	}
	managerToken := loginToken(t, r, "manager", "secret123")
	if got := doJSON(r, http.MethodGet, "/api/users", managerToken, nil).Code; got != http.StatusOK {
		t.Fatalf("new admin GET /api/users = %d, want 200", got)
	}
	manager := userRowByUsername(t, db, "manager")
	if manager.Role != database.RoleAdmin {
		t.Fatalf("created manager role in db = %q, want admin", manager.Role)
	}

	// 统计把超级管理员与管理算在一起，全局数字不受搜索/分页影响
	stats := decode(t, doJSON(r, http.MethodGet, "/api/users/stats", superToken, nil))["data"].(map[string]interface{})
	for key, want := range map[string]float64{"total": 3, "admins": 2, "active": 3, "disabled": 0} {
		if got := stats[key].(float64); got != want {
			t.Fatalf("stats %s = %v, want %v", key, got, want)
		}
	}

	// 重名 / 短密码 / 伪造 super_admin 角色都要被拒
	if got := doJSON(r, http.MethodPost, "/api/users", superToken, map[string]string{"username": "manager", "password": "secret123"}).Code; got != http.StatusConflict {
		t.Fatalf("duplicate create = %d, want 409", got)
	}
	if got := doJSON(r, http.MethodPost, "/api/users", superToken, map[string]string{"username": "short", "password": "123"}).Code; got != http.StatusBadRequest {
		t.Fatalf("short password create = %d, want 400", got)
	}
	if got := doJSON(r, http.MethodPost, "/api/users", superToken, map[string]string{"username": "fake", "password": "secret123", "role": "super_admin"}).Code; got != http.StatusBadRequest {
		t.Fatalf("create second super admin = %d, want 400", got)
	}
}

// 只有超级管理员可以添加或管理管理员；超级管理员自己受保护，任何人都改不了。
func TestOnlySuperAdminCanManageAdminsAndSuperAdminIsProtected(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	superToken := registerUser(t, r, "boss", "secret123")
	registerUser(t, r, "worker1", "secret123")

	// 超级管理员添加一个管理员 manager，再直接提升 worker1 为管理员做对照
	if w := doJSON(r, http.MethodPost, "/api/users", superToken, map[string]string{"username": "manager", "password": "secret123"}); w.Code != http.StatusOK {
		t.Fatalf("create manager = %d: %s", w.Code, w.Body.String())
	}
	managerToken := loginToken(t, r, "manager", "secret123")
	workerID := userRowByUsername(t, db, "worker1").ID

	// 普通管理员不能添加管理员，也不能升/降角色
	if got := doJSON(r, http.MethodPost, "/api/users", managerToken, map[string]string{"username": "another", "password": "secret123"}).Code; got != http.StatusForbidden {
		t.Fatalf("plain admin create admin = %d, want 403", got)
	}
	if got := doJSON(r, http.MethodPut, "/api/users/"+fmtUint(workerID), managerToken, map[string]interface{}{"role": "admin"}).Code; got != http.StatusForbidden {
		t.Fatalf("plain admin promote role = %d, want 403", got)
	}

	// 超级管理员受保护：降级 / 禁用 / 删除 / 重置密码 都是 403（普通管理员发起）
	for _, path := range []string{"/api/users/1/password"} {
		w := doJSON(r, http.MethodPut, path, managerToken, map[string]string{"new_password": "hacked123"})
		if w.Code != http.StatusForbidden {
			t.Fatalf("manager reset super admin password = %d: %s", w.Code, w.Body.String())
		}
	}
	if got := doJSON(r, http.MethodPut, "/api/users/1", managerToken, map[string]interface{}{"role": "user"}).Code; got != http.StatusForbidden {
		t.Fatalf("manager demote super admin = %d, want 403", got)
	}
	if got := doJSON(r, http.MethodPut, "/api/users/1/status", managerToken, nil).Code; got != http.StatusForbidden {
		t.Fatalf("manager disable super admin = %d, want 403", got)
	}
	if got := doJSON(r, http.MethodDelete, "/api/users/1", managerToken, nil).Code; got != http.StatusForbidden {
		t.Fatalf("manager delete super admin = %d, want 403", got)
	}
	// 超级管理员自己也不能通过用户管理接口降级 / 禁用 / 删除 / 重置自己
	if got := doJSON(r, http.MethodPut, "/api/users/1", superToken, map[string]interface{}{"role": "user"}).Code; got != http.StatusForbidden {
		t.Fatalf("super admin self demote = %d, want 403", got)
	}
	if got := doJSON(r, http.MethodPut, "/api/users/1/status", superToken, nil).Code; got != http.StatusForbidden {
		t.Fatalf("super admin self disable = %d, want 403", got)
	}
	// （自己的账号在前面已有通用的「不能删除自己的账号」400 守卫，同样拒绝）
	if got := doJSON(r, http.MethodDelete, "/api/users/1", superToken, nil).Code; got != http.StatusBadRequest && got != http.StatusForbidden {
		t.Fatalf("super admin self delete = %d, want 400/403", got)
	}
	if got := doJSON(r, http.MethodPut, "/api/users/1/password", superToken, map[string]string{"new_password": "newpass123"}).Code; got != http.StatusForbidden {
		t.Fatalf("super admin reset own password via admin api = %d, want 403", got)
	}

	// 普通管理员不能动其他管理员（manager 由超级管理员创建，另一个管理员 admin2）
	if w := doJSON(r, http.MethodPost, "/api/users", superToken, map[string]string{"username": "admin2", "password": "secret123"}); w.Code != http.StatusOK {
		t.Fatalf("create admin2 = %d: %s", w.Code, w.Body.String())
	}
	admin2ID := userRowByUsername(t, db, "admin2").ID
	if got := doJSON(r, http.MethodPut, "/api/users/"+fmtUint(admin2ID), managerToken, map[string]interface{}{"role": "user"}).Code; got != http.StatusForbidden {
		t.Fatalf("manager demote another admin = %d, want 403", got)
	}
	if got := doJSON(r, http.MethodDelete, "/api/users/"+fmtUint(admin2ID), managerToken, nil).Code; got != http.StatusForbidden {
		t.Fatalf("manager delete another admin = %d, want 403", got)
	}

	// 普通管理员仍可管理普通用户：重置普通用户密码并让新密码生效
	if w := doJSON(r, http.MethodPut, "/api/users/"+fmtUint(workerID)+"/password", managerToken, map[string]string{"new_password": "newpass123"}); w.Code != http.StatusOK {
		t.Fatalf("manager reset normal user password = %d: %s", w.Code, w.Body.String())
	}
	loginToken(t, r, "worker1", "newpass123")

	// 超级管理员可以任命与取消管理员
	if got := doJSON(r, http.MethodPut, "/api/users/"+fmtUint(workerID), superToken, map[string]interface{}{"role": "admin"}).Code; got != http.StatusOK {
		t.Fatalf("super admin promote = %d, want 200", got)
	}
	if got := doJSON(r, http.MethodPut, "/api/users/"+fmtUint(workerID), superToken, map[string]interface{}{"role": "user"}).Code; got != http.StatusOK {
		t.Fatalf("super admin demote = %d, want 200", got)
	}
}

func fmtUint(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}

// 旧库升级：没有超级管理员时，把最早注册（id 最小）的现存账号设为超级管理员；
// 已有超级管理员时不改动；空库无操作；重复调用幂等。
func TestEnsureSuperAdminMigratesLegacyDatabase(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	if err := user.EnsureSuperAdmin(db); err != nil {
		t.Fatal(err)
	}

	legacy := []database.User{
		{Username: "first", Password: "x", Role: database.RoleAdmin, Status: 1},
		{Username: "second", Password: "x", Role: database.RoleAdmin, Status: 1},
		{Username: "third", Password: "x", Role: database.RoleUser, Status: 1},
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := user.EnsureSuperAdmin(db); err != nil {
		t.Fatal(err)
	}
	if got := userRowByUsername(t, db, "first").Role; got != database.RoleSuperAdmin {
		t.Fatalf("earliest legacy account role = %q, want super_admin", got)
	}
	if got := userRowByUsername(t, db, "second").Role; got != database.RoleAdmin {
		t.Fatalf("other admins should stay admin, got %q", got)
	}
	if got := userRowByUsername(t, db, "third").Role; got != database.RoleUser {
		t.Fatalf("normal user should stay user, got %q", got)
	}
	// 幂等：已有超级管理员后再调用不得把别人换掉
	if err := user.EnsureSuperAdmin(db); err != nil {
		t.Fatal(err)
	}
	if got := userRowByUsername(t, db, "first").Role; got != database.RoleSuperAdmin {
		t.Fatalf("super admin changed on second run: %q", got)
	}
	if got := userRowByUsername(t, db, "second").Role; got != database.RoleAdmin {
		t.Fatalf("second admin changed on second run: %q", got)
	}
}
