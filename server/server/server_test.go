package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"smallgo/server/auth"
	"smallgo/server/config"
	"smallgo/server/database"
	"smallgo/server/middleware"
	_ "smallgo/server/qrcode"
	"smallgo/server/sysconfig"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// setupTestRouter spins up the full router against a fresh temp-dir SQLite DB.
func setupTestRouter(t *testing.T) (*gin.Engine, *gorm.DB, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	db, err := database.InitDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("init db: %v", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := sysconfig.InitDefaultConfigs(db); err != nil {
		t.Fatalf("init configs: %v", err)
	}
	secret, err := sysconfig.GetConfig(db, "jwt_secret", 0)
	if err != nil || secret == "" {
		t.Fatalf("jwt secret: %v", err)
	}

	cfg := config.Config{
		CORSOrigin: "*",
		RateLimit:  0, // unlimited for tests
		UploadDir:  filepath.Join(dir, "uploads"),
	}
	return NewRouter(cfg, db, secret), db, dir
}

func setupFnOSTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := database.InitDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("init db: %v", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := sysconfig.InitDefaultConfigs(db); err != nil {
		t.Fatalf("init configs: %v", err)
	}
	secret, err := sysconfig.GetConfig(db, "jwt_secret", 0)
	if err != nil || secret == "" {
		t.Fatalf("jwt secret: %v", err)
	}
	cfg := config.Config{CORSOrigin: "*", RateLimit: 0, FnOSApp: true, GatewayPrefix: "/app/techfunway-worklog"}
	return NewRouter(cfg, db, secret), db
}

func doJSON(r http.Handler, method, path, token string, body interface{}) *httptest.ResponseRecorder {
	var buf io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func doFnOSJSON(r http.Handler, method, path, uid, username string, body interface{}) *httptest.ResponseRecorder {
	var buf io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if uid != "" {
		req.Header.Set("X-Trim-Userid", uid)
		req.Header.Set("X-Trim-Username", username)
		req.Header.Set("X-Trim-Isadmin", "true")
		req = req.WithContext(middleware.MarkFnOSGateway(req.Context()))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func doAPIKey(r http.Handler, method, path, apiKey string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("X-API-Key", apiKey)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func doUpload(r http.Handler, token, filename string, content []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("file", filename)
	_, _ = part.Write(content)
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/upload", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	r.ServeHTTP(recorder, req)
	return recorder
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	return m
}

func registerUser(t *testing.T, r http.Handler, username, password string) string {
	t.Helper()
	w := doJSON(r, "POST", "/api/auth/register", "", map[string]string{"username": username, "password": password})
	if w.Code != http.StatusOK {
		t.Fatalf("register %s: status %d body %s", username, w.Code, w.Body.String())
	}
	data := decode(t, w)["data"].(map[string]interface{})
	return data["token"].(string)
}

func TestHealthAndVersion(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	for _, path := range []string{"/api/health", "/api/version"} {
		w := doJSON(r, "GET", path, "", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, w.Code)
		}
		if decode(t, w)["code"].(float64) != 0 {
			t.Fatalf("%s: non-zero code", path)
		}
	}
}

func TestFirstUserBecomesAdminAndLogin(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")

	w := doJSON(r, "POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("login status %d", w.Code)
	}
	user := decode(t, w)["data"].(map[string]interface{})["user"].(map[string]interface{})
	if user["role"] != "super_admin" {
		t.Fatalf("first user role = %v, want super_admin", user["role"])
	}

	// Wrong password is rejected.
	w = doJSON(r, "POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "nope"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d, want 401", w.Code)
	}
}

func TestFnOSOneClickLoginAndBinding(t *testing.T) {
	r, db := setupFnOSTestRouter(t)
	const base = "/app/techfunway-worklog/api/auth/fnos"

	w := doFnOSJSON(r, http.MethodGet, base+"/identity", "1000", "nas-admin", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("fnos identity status %d body %s", w.Code, w.Body.String())
	}
	identity := decode(t, w)["data"].(map[string]interface{})
	if identity["fnos_username"] != "nas-admin" {
		t.Fatalf("unexpected fnos identity: %#v", identity)
	}

	// A gateway-authenticated NAS account without a binding is guided to bind.
	w = doFnOSJSON(r, http.MethodPost, base+"/login", "1000", "nas-admin", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("unbound fnos login status %d body %s", w.Code, w.Body.String())
	}
	data := decode(t, w)["data"].(map[string]interface{})
	if data["binding_required"] != true || data["fnos_username"] != "nas-admin" || data["has_accounts"] != false || data["suggested_mode"] != "register" || data["suggested_username"] != "" {
		t.Fatalf("unexpected unbound fnos result: %#v", data)
	}

	// The first application account is created and atomically bound to the NAS
	// UID, retaining the normal first-user-admin contract.
	w = doFnOSJSON(r, http.MethodPost, base+"/bind", "1000", "nas-admin", map[string]string{
		"mode": "register", "username": "smallgo-admin", "password": "secret123",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("fnos register/bind status %d body %s", w.Code, w.Body.String())
	}
	bound := decode(t, w)["data"].(map[string]interface{})
	if bound["token"] == "" || bound["user"].(map[string]interface{})["role"] != "super_admin" {
		t.Fatalf("unexpected bound result: %#v", bound)
	}
	var user database.User
	if err := db.Where("username = ?", "smallgo-admin").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.FnOSUserID == nil || *user.FnOSUserID != 1000 || user.FnOSUsername != "nas-admin" {
		t.Fatalf("fnos binding not persisted: %#v", user)
	}

	// Later one-click logins require no application password.
	w = doFnOSJSON(r, http.MethodPost, base+"/login", "1000", "renamed-nas-admin", nil)
	if w.Code != http.StatusOK || decode(t, w)["data"].(map[string]interface{})["token"] == "" {
		t.Fatalf("bound fnos login failed: status %d body %s", w.Code, w.Body.String())
	}
	if err := db.First(&user, user.ID).Error; err != nil || user.FnOSUsername != "renamed-nas-admin" {
		t.Fatalf("fnos username refresh failed: user=%#v err=%v", user, err)
	}

	// Prefer binding an existing application account instead of accidentally
	// creating another data silo when a NAS identity has not been linked yet.
	w = doJSON(r, http.MethodPost, "/app/techfunway-worklog/api/auth/register", "", map[string]string{"username": "same-name", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("create matching account: status %d body %s", w.Code, w.Body.String())
	}
	w = doFnOSJSON(r, http.MethodPost, base+"/login", "3000", "same-name", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("matching fnos login status %d body %s", w.Code, w.Body.String())
	}
	data = decode(t, w)["data"].(map[string]interface{})
	if data["binding_required"] != true || data["has_accounts"] != true || data["suggested_mode"] != "bind" || data["suggested_username"] != "same-name" {
		t.Fatalf("matching account should suggest bind: %#v", data)
	}

	w = doFnOSJSON(r, http.MethodPost, base+"/login", "4000", "different-nas-name", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("different-name fnos login status %d body %s", w.Code, w.Body.String())
	}
	data = decode(t, w)["data"].(map[string]interface{})
	if data["binding_required"] != true || data["has_accounts"] != true || data["suggested_mode"] != "bind" || data["suggested_username"] != "" {
		t.Fatalf("existing accounts should require login and bind: %#v", data)
	}

	// A later NAS user can bind an existing application account by proving its
	// password, even though that account was not created through fnOS.
	w = doJSON(r, http.MethodPost, "/app/techfunway-worklog/api/auth/register", "", map[string]string{"username": "existing-user", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("create existing account: status %d body %s", w.Code, w.Body.String())
	}
	w = doFnOSJSON(r, http.MethodPost, base+"/bind", "2000", "nas-user", map[string]string{
		"mode": "bind", "username": "existing-user", "password": "secret123",
	})
	if w.Code != http.StatusOK || decode(t, w)["data"].(map[string]interface{})["token"] == "" {
		t.Fatalf("existing account fnos bind failed: status %d body %s", w.Code, w.Body.String())
	}
}

func TestGatewayImplicitSessionAndLogoutSuppression(t *testing.T) {
	r, _ := setupFnOSTestRouter(t)
	const base = "/app/techfunway-worklog/api"

	// Bind a NAS user to an application account (explicit fnOS bind).
	w := doFnOSJSON(r, http.MethodPost, base+"/auth/fnos/bind", "1000", "nas-admin", map[string]string{
		"mode": "register", "username": "nas-bound", "password": "secret123",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bind: status %d body %s", w.Code, w.Body.String())
	}

	// With no Authorization header at all, the gateway-injected NAS identity
	// alone authenticates the bound account, and checkAuth reports the session
	// as gateway-owned.
	w = doFnOSJSON(r, http.MethodGet, base+"/auth/check", "1000", "nas-admin", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("gateway check: status %d body %s", w.Code, w.Body.String())
	}
	check := decode(t, w)["data"].(map[string]interface{})
	if check["authenticated"] != true || check["session_source"] != "gateway" {
		t.Fatalf("expected gateway session: %#v", check)
	}

	// Explicit logout records a durable suppression: the same gateway identity
	// no longer authenticates, and repeated logouts stay idempotent.
	w = doFnOSJSON(r, http.MethodPost, base+"/auth/logout", "1000", "nas-admin", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("logout: status %d body %s", w.Code, w.Body.String())
	}
	w = doFnOSJSON(r, http.MethodPost, base+"/auth/logout", "1000", "nas-admin", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("repeat logout: status %d body %s", w.Code, w.Body.String())
	}
	w = doFnOSJSON(r, http.MethodGet, base+"/auth/check", "1000", "nas-admin", nil)
	check = decode(t, w)["data"].(map[string]interface{})
	if check["authenticated"] != false {
		t.Fatalf("gateway session should be suppressed after logout: %#v", check)
	}

	// An explicit password login clears the suppression, restoring the
	// gateway implicit session.
	w = doJSON(r, http.MethodPost, base+"/auth/login", "", map[string]string{"username": "nas-bound", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("login after logout: status %d body %s", w.Code, w.Body.String())
	}
	token := decode(t, w)["data"].(map[string]interface{})["token"].(string)
	w = doFnOSJSON(r, http.MethodGet, base+"/auth/check", "1000", "nas-admin", nil)
	check = decode(t, w)["data"].(map[string]interface{})
	if check["authenticated"] != true || check["session_source"] != "gateway" {
		t.Fatalf("suppression should clear after explicit login: %#v", check)
	}

	// The application JWT keeps working as before (direct-port sessions).
	w = doJSON(r, http.MethodGet, base+"/auth/me", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("jwt me: status %d body %s", w.Code, w.Body.String())
	}

	// A NAS user with no bound account stays anonymous even on the gateway.
	w = doFnOSJSON(r, http.MethodGet, base+"/auth/check", "9999", "stranger", nil)
	check = decode(t, w)["data"].(map[string]interface{})
	if check["authenticated"] != false {
		t.Fatalf("unbound NAS identity must not authenticate: %#v", check)
	}
}

// TestGatewayPasswordLoginSessionViaCookie：网关域上账密注册/登录不再绑定飞牛
// 身份，应用会话靠登录响应种下的 HttpOnly cookie 维持——后续请求只带 cookie
// （网关域前端不带 Authorization）就能认出账号，session_source 是 app。
func TestGatewayPasswordLoginSessionViaCookie(t *testing.T) {
	r, db := setupFnOSTestRouter(t)
	const base = "/app/techfunway-worklog/api/auth"

	// 注册时即便网关注入了飞牛身份也不得绑定。
	w := doFnOSJSON(r, http.MethodPost, base+"/register", "1000", "nas-admin", map[string]string{"username": "admin", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("gateway register status %d body %s", w.Code, w.Body.String())
	}
	var admin database.User
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if admin.FnOSUserID != nil {
		t.Fatalf("gateway register must not bind fn_os_user_id, got %v", *admin.FnOSUserID)
	}
	cookie := sessionCookieOf(t, w)
	if cookie.Path != "/app/techfunway-worklog" || !cookie.HttpOnly || cookie.MaxAge <= 0 {
		t.Fatalf("gateway register must issue app session cookie, got %#v", cookie)
	}
	if cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("app session cookie attrs = secure:%v sameSite:%v, want false/lax", cookie.Secure, cookie.SameSite)
	}

	// 只带 cookie（不带 Authorization）的后续请求能认出该账号。
	checkWithCookie := func() map[string]interface{} {
		w := doFnOSJSONWithCookie(r, http.MethodGet, base+"/check", "1000", "nas-admin", nil, cookie)
		if w.Code != http.StatusOK {
			t.Fatalf("cookie check status %d body %s", w.Code, w.Body.String())
		}
		return decode(t, w)["data"].(map[string]interface{})
	}
	data := checkWithCookie()
	if data["authenticated"] != true {
		t.Fatalf("cookie session must authenticate: %#v", data)
	}
	if data["session_source"] != "app" {
		t.Fatalf("cookie session source = %v, want app", data["session_source"])
	}
	if u := data["user"].(map[string]interface{}); u["username"] != "admin" {
		t.Fatalf("cookie session user = %v, want admin", u["username"])
	}

	// 退出登录要清掉会话 cookie，网关域上光清前端退不掉。
	w = doFnOSJSONWithCookie(r, http.MethodPost, base+"/logout", "1000", "nas-admin", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("logout status %d body %s", w.Code, w.Body.String())
	}
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.Name == "token" && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("logout must clear the app session cookie, got %v", w.Result().Cookies())
	}

	// 账密登录同样种 cookie（不只是注册路径）。
	w = doFnOSJSON(r, http.MethodPost, base+"/login", "1000", "nas-admin", map[string]string{"username": "admin", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("gateway login status %d body %s", w.Code, w.Body.String())
	}
	cookie = sessionCookieOf(t, w)
	if cookie.Path != "/app/techfunway-worklog" || !cookie.HttpOnly || cookie.MaxAge <= 0 {
		t.Fatalf("gateway login must issue app session cookie, got %#v", cookie)
	}
	if data := checkWithCookie(); data["authenticated"] != true || data["session_source"] != "app" {
		t.Fatalf("login cookie session invalid: %#v", data)
	}
}

// TestDirectPortLoginDoesNotSetSessionCookie：直连端口（非网关部署）沿用原来的
// Bearer token，响应里不种会话 cookie，行为保持不变。
func TestDirectPortLoginDoesNotSetSessionCookie(t *testing.T) {
	r, _, _ := setupTestRouter(t)

	for _, path := range []string{"/api/auth/register", "/api/auth/login"} {
		w := doJSON(r, http.MethodPost, path, "", map[string]string{"username": "admin", "password": "secret123"})
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d body %s", path, w.Code, w.Body.String())
		}
		if cookie := tokenCookieOf(w); cookie != nil {
			t.Fatalf("direct-port %s must not set app session cookie, got %#v", path, cookie)
		}
	}
}

// TestFnOSFlowsClearAppSessionCookie：飞牛一键登录/绑定会恢复「会话归网关所有」
// 的语义，必须先清掉残留的应用会话 cookie，避免它抢在网关隐式认人前面。
func TestFnOSFlowsClearAppSessionCookie(t *testing.T) {
	r, _ := setupFnOSTestRouter(t)
	const base = "/app/techfunway-worklog/api/auth"

	w := doFnOSJSON(r, http.MethodPost, base+"/register", "1000", "nas-admin", map[string]string{"username": "admin", "password": "secret123"})
	if w.Code != http.StatusOK {
		t.Fatalf("register status %d body %s", w.Code, w.Body.String())
	}
	cookie := sessionCookieOf(t, w)

	// 未绑定的 NAS 用户走一键登录：返回 binding_required，同时清掉 cookie。
	w = doFnOSJSONWithCookie(r, http.MethodPost, base+"/fnos/login", "1000", "nas-admin", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("fnos login status %d body %s", w.Code, w.Body.String())
	}
	if !responseClearsTokenCookie(w) {
		t.Fatalf("fnos login must clear the app session cookie, got %v", w.Result().Cookies())
	}

	// 绑定流程同样先清 cookie。
	w = doFnOSJSONWithCookie(r, http.MethodPost, base+"/fnos/bind", "2000", "nas-user", map[string]string{
		"mode": "bind", "username": "admin", "password": "secret123",
	}, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("fnos bind status %d body %s", w.Code, w.Body.String())
	}
	if !responseClearsTokenCookie(w) {
		t.Fatalf("fnos bind must clear the app session cookie, got %v", w.Result().Cookies())
	}
}

// sessionCookieOf 取响应里的应用会话 cookie（不存在则失败）。
func sessionCookieOf(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookie := tokenCookieOf(w)
	if cookie == nil {
		t.Fatalf("no token cookie, headers: %v", w.Header().Values("Set-Cookie"))
	}
	return cookie
}

// tokenCookieOf 取响应里的应用会话 cookie（不存在则返回 nil）。
func tokenCookieOf(w *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == "token" {
			return cookie
		}
	}
	return nil
}

// responseClearsTokenCookie 判断响应是否下发了「删除 token cookie」的指令。
func responseClearsTokenCookie(w *httptest.ResponseRecorder) bool {
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == "token" && cookie.MaxAge < 0 {
			return true
		}
	}
	return false
}

// doFnOSJSONWithCookie 在网关请求上追加应用会话 cookie。
func doFnOSJSONWithCookie(r http.Handler, method, path, uid, username string, body interface{}, cookie *http.Cookie) *httptest.ResponseRecorder {
	var buf io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if uid != "" {
		req.Header.Set("X-Trim-Userid", uid)
		req.Header.Set("X-Trim-Username", username)
		req.Header.Set("X-Trim-Isadmin", "true")
		req = req.WithContext(middleware.MarkFnOSGateway(req.Context()))
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestFnOSAuthIsUnavailableOutsideGatewayMode(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	if got := doFnOSJSON(r, http.MethodGet, "/api/auth/fnos/identity", "1000", "nas-admin", nil).Code; got != http.StatusNotFound {
		t.Fatalf("non-fnos deployment exposed fnos identity route: status %d", got)
	}
	if got := doFnOSJSON(r, http.MethodPost, "/api/auth/fnos/login", "1000", "nas-admin", nil).Code; got != http.StatusNotFound {
		t.Fatalf("non-fnos deployment exposed fnos login route: status %d", got)
	}
}

func TestFnOSBindingRequiresGatewayIdentity(t *testing.T) {
	r, _ := setupFnOSTestRouter(t)
	if got := doFnOSJSON(r, http.MethodPost, "/app/techfunway-worklog/api/auth/fnos/bind", "", "", map[string]string{
		"mode": "register", "username": "admin", "password": "secret123",
	}).Code; got != http.StatusUnauthorized {
		t.Fatalf("missing gateway identity status %d, want 401", got)
	}

	// TCP clients can forge header names. Only ConnContext on the Unix-socket
	// listener marks requests as a trusted fnOS gateway request.
	req := httptest.NewRequest(http.MethodPost, "/app/techfunway-worklog/api/auth/fnos/login", nil)
	req.Header.Set("X-Trim-Userid", "1000")
	req.Header.Set("X-Trim-Username", "nas-admin")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("untrusted fnos headers status %d, want 401", w.Code)
	}
}

func TestFnOSListensOnPortAndGatewaySocket(t *testing.T) {
	socketFile, err := os.CreateTemp("/tmp", "smallgo-fnos-")
	if err != nil {
		t.Fatal(err)
	}
	socket := socketFile.Name()
	if err := socketFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(socket); err != nil {
		t.Fatal(err)
	}
	listeners, err := listen(config.Config{
		Port:          0,
		FnOSApp:       true,
		GatewaySocket: socket,
		GatewayPrefix: "/app/techfunway-worklog",
	})
	if err != nil {
		t.Fatalf("listen fnos: %v", err)
	}
	defer os.Remove(socket)
	defer func() {
		for _, listener := range listeners {
			listener.Listener.Close()
		}
	}()
	if len(listeners) != 2 || listeners[0].Listener.Addr().Network() != "tcp" || !listeners[1].IsFnOSGateway || listeners[1].Listener.Addr().Network() != "unix" {
		t.Fatalf("unexpected fnos listeners: %#v", listeners)
	}
	tcpAddr, ok := listeners[0].Listener.Addr().(*net.TCPAddr)
	if !ok || !tcpAddr.IP.IsUnspecified() {
		t.Fatalf("fnos direct port must remain LAN-reachable, got %v", listeners[0].Listener.Addr())
	}
}

func TestFnOSDirectAndGatewayRouteIsolation(t *testing.T) {
	_, db := setupFnOSTestRouter(t)
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>direct</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{FnOSApp: true, GatewayPrefix: "/app/techfunway-worklog", WebDir: webDir, CORSOrigin: "*"}
	directCfg := cfg
	directCfg.FnOSApp = false
	directCfg.GatewayPrefix = ""
	direct := newDirectHandler(NewRouter(directCfg, db, "test-secret"), directCfg)
	gateway := NewRouter(cfg, db, "test-secret")
	for _, tc := range []struct {
		name    string
		handler http.Handler
		path    string
		want    int
	}{
		{"direct root", direct, "/", http.StatusOK},
		{"direct api", direct, "/api/health", http.StatusOK},
		{"direct fnos login absent", direct, "/api/auth/fnos/login", http.StatusNotFound},
		{"direct fnos entry absent", direct, "/fnos-entry.html", http.StatusNotFound},
		{"direct prefixed api blocked", direct, "/app/techfunway-worklog/api/health", http.StatusNotFound},
		{"gateway bare api blocked", gateway, "/api/health", http.StatusNotFound},
		{"gateway api", gateway, "/app/techfunway-worklog/api/health", http.StatusOK},
		{"gateway outside prefix blocked", gateway, "/admin", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", w.Code, w.Body.String(), tc.want)
			}
		})
	}
}

func TestShortPasswordRejected(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	w := doJSON(r, "POST", "/api/auth/register", "", map[string]string{"username": "bob", "password": "123"})
	if w.Code == http.StatusOK {
		t.Fatalf("short password accepted")
	}
}

func TestJWTSecretNeverLeaked(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	token := registerUser(t, r, "admin", "secret123")

	for _, path := range []string{"/api/configs", "/api/configs/system", "/api/configs/public", "/api/configs/meta", "/api/configs/user/meta"} {
		w := doJSON(r, "GET", path, token, nil)
		if strings.Contains(w.Body.String(), "jwt_secret") {
			t.Fatalf("%s leaked jwt_secret: %s", path, w.Body.String())
		}
	}

	// jwt_secret must not be writable via the config API.
	w := doJSON(r, "PUT", "/api/configs", token, map[string]string{"key": "jwt_secret", "value": "hacked"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("updating jwt_secret: status %d, want 403", w.Code)
	}
}

func TestConfigRequiresAuth(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	w := doJSON(r, "GET", "/api/configs", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /configs status = %d, want 401", w.Code)
	}
}

func TestAdminEndpointsForbiddenForNormalUser(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123") // first user = admin
	userTok := registerUser(t, r, "bob", "secret123")

	w := doJSON(r, "GET", "/api/users", userTok, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("normal user GET /users = %d, want 403", w.Code)
	}
}

func TestCredentialsReflectCurrentUserState(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	adminToken := registerUser(t, r, "admin", "secret123")
	bobToken := registerUser(t, r, "bob", "secret123")

	me := doJSON(r, http.MethodGet, "/api/auth/me", bobToken, nil)
	apiKey := decode(t, me)["data"].(map[string]interface{})["api_key"].(string)
	if err := db.Model(&database.User{}).Where("username = ?", "bob").Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if got := doJSON(r, http.MethodGet, "/api/auth/me", bobToken, nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("disabled user's JWT returned %d, want 401", got)
	}
	if got := doAPIKey(r, http.MethodGet, "/api/auth/me", apiKey).Code; got != http.StatusUnauthorized {
		t.Fatalf("disabled user's API key returned %d, want 401", got)
	}

	if got := doJSON(r, http.MethodGet, "/api/users", adminToken, nil).Code; got != http.StatusOK {
		t.Fatalf("active admin token returned %d", got)
	}
}

func TestJWTUsesCurrentRoleAndPasswordVersion(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	adminToken := registerUser(t, r, "admin", "secret123")
	registerUser(t, r, "bob", "secret123")
	role := "admin"
	if got := doJSON(r, http.MethodPut, "/api/users/2", adminToken, map[string]interface{}{"role": role}).Code; got != http.StatusOK {
		t.Fatalf("promote bob returned %d", got)
	}
	bobToken := loginToken(t, r, "bob", "secret123")
	role = "user"
	if got := doJSON(r, http.MethodPut, "/api/users/2", adminToken, map[string]interface{}{"role": role}).Code; got != http.StatusOK {
		t.Fatalf("demote bob returned %d", got)
	}
	if got := doJSON(r, http.MethodGet, "/api/users", bobToken, nil).Code; got != http.StatusForbidden {
		t.Fatalf("demoted user's old JWT returned %d, want 403", got)
	}

	freshToken := loginToken(t, r, "bob", "secret123")
	changed := doJSON(r, http.MethodPut, "/api/auth/password", freshToken, map[string]string{
		"old_password": "secret123", "new_password": "newsecret123",
	})
	if changed.Code != http.StatusOK {
		t.Fatalf("change password returned %d: %s", changed.Code, changed.Body.String())
	}
	if got := doJSON(r, http.MethodGet, "/api/auth/me", freshToken, nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("pre-change JWT returned %d, want 401", got)
	}
	loginToken(t, r, "bob", "newsecret123")
}

func TestLegacyBrowserPasswordMigratesOnLogin(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	sum := sha256.Sum256([]byte("secret123"))
	legacyBrowserPassword := hex.EncodeToString(sum[:])
	registerUser(t, r, "admin", legacyBrowserPassword)

	loginToken(t, r, "admin", "secret123")
	var admin database.User
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if !auth.VerifyPassword(admin.Password, "secret123") {
		t.Fatal("legacy browser-side SHA-256 password was not migrated")
	}
}

func TestUserListPaginated(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	token := registerUser(t, r, "admin", "secret123")

	w := doJSON(r, "GET", "/api/users?page=1&pageSize=10", token, nil)
	data := decode(t, w)["data"].(map[string]interface{})
	for _, key := range []string{"items", "total", "page", "pageSize"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("list response missing %q: %v", key, data)
		}
	}
}

func TestUpdateUserMassAssignmentGuard(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")
	registerUser(t, r, "bob", "secret123") // id 2

	token := loginToken(t, r, "admin", "secret123")
	// Attempt to overwrite username + password alongside a legit status change.
	doJSON(r, "PUT", "/api/users/2", token, map[string]interface{}{
		"username": "hacker", "password": "x", "status": 0,
	})

	var bob database.User
	if err := db.First(&bob, 2).Error; err != nil {
		t.Fatal(err)
	}
	if bob.Username != "bob" {
		t.Fatalf("username was mass-assigned to %q", bob.Username)
	}
	if bob.Status != 0 {
		t.Fatalf("legit status change not applied, status = %d", bob.Status)
	}
}

func TestCannotRemoveLastAdmin(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123") // id 1, only admin
	token := loginToken(t, r, "admin", "secret123")

	// Demote the only admin -> rejected.
	role := "user"
	w := doJSON(r, "PUT", "/api/users/1", token, map[string]interface{}{"role": role})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("demote last admin status = %d, want 400", w.Code)
	}

	// Disable the only admin via toggle -> rejected.
	w = doJSON(r, "PUT", "/api/users/1/status", token, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("disable last admin status = %d, want 400", w.Code)
	}
}

func TestAuditLogRecordsLogin(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")
	token := loginToken(t, r, "admin", "secret123")

	w := doJSON(r, "GET", "/api/audit-logs", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("audit list status %d", w.Code)
	}
	items := decode(t, w)["data"].(map[string]interface{})["items"].([]interface{})
	found := false
	for _, it := range items {
		if it.(map[string]interface{})["action"] == "login" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no login entry in audit log: %s", w.Body.String())
	}
}

func TestAuditLogRecordsSuccessfulAuthenticatedWrite(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	token := registerUser(t, r, "admin", "secret123")

	w := doJSON(r, http.MethodPut, "/api/configs", token, map[string]string{"key": "site_title", "value": "审计测试"})
	if w.Code != http.StatusOK {
		t.Fatalf("config update status %d: %s", w.Code, w.Body.String())
	}
	var count int64
	if err := db.Model(&database.AuditLog{}).Where("action = ?", "put_api_configs").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("generic audit count = %d, want 1", count)
	}
}

// TestRegisterErrorCodeContract locks in the documented error-code mapping
// documented in AGENTS.md: user-exists → HTTP 409 code 1001, register
// disabled → HTTP 403 code 1003. A previous version regressed this contract
// by string-matching English error messages that lived in a different
// package than the (Chinese) sentinels — this test fails the moment that
// matching drift returns.
func TestRegisterErrorCodeContract(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")

	dup := doJSON(r, "POST", "/api/auth/register", "", map[string]string{"username": "admin", "password": "secret123"})
	if dup.Code != http.StatusConflict {
		t.Fatalf("duplicate register: HTTP %d, want 409; body=%s", dup.Code, dup.Body.String())
	}
	if got := int(decode(t, dup)["code"].(float64)); got != 1001 {
		t.Fatalf("duplicate register: code %d, want 1001", got)
	}

	adminToken := loginToken(t, r, "admin", "secret123")
	disable := doJSON(r, "PUT", "/api/configs", adminToken, map[string]string{"key": "allow_register", "value": "false"})
	if disable.Code != http.StatusOK {
		t.Fatalf("disable allow_register: HTTP %d, body=%s", disable.Code, disable.Body.String())
	}

	blocked := doJSON(r, "POST", "/api/auth/register", "", map[string]string{"username": "newbie", "password": "secret123"})
	if blocked.Code != http.StatusForbidden {
		t.Fatalf("register while disabled: HTTP %d, want 403; body=%s", blocked.Code, blocked.Body.String())
	}
	if got := int(decode(t, blocked)["code"].(float64)); got != 1003 {
		t.Fatalf("register while disabled: code %d, want 1003", got)
	}
}

// TestLoginGenericErrorDoesNotEnumerateUsers 锁死登录报错的两条性质
// （2026-12-12 随 v0.8.0 改口径：被禁用账号在密码正确时给出可行动提示）：
//  1. 防枚举仍然成立——只要密码不对（账号存不存在都一样），提示必须完全相同，
//     攻击者拿不到任何「这个账号存在」的信号；
//  2. 密码已经正确时才可以区分「被禁用」：此时对方已掌握口令，提示禁用不再泄露
//     额外信息，却能让本人知道该去找管理员，而不是反复怀疑自己记错密码。
func TestLoginGenericErrorDoesNotEnumerateUsers(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")

	// 直接把 admin 置为停用，避开「最后一个管理员不能禁用」的守卫。
	if err := db.Model(&database.User{}).Where("id = ?", 1).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}

	disabledResp := doJSON(r, "POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "secret123"})
	missingResp := doJSON(r, "POST", "/api/auth/login", "", map[string]string{"username": "ghost", "password": "secret123"})

	if disabledResp.Code != http.StatusUnauthorized || missingResp.Code != http.StatusUnauthorized {
		t.Fatalf("两种情况都应返回 401：停用=%d 不存在=%d", disabledResp.Code, missingResp.Code)
	}
	disabledMsg := decode(t, disabledResp)["message"]
	missingMsg := decode(t, missingResp)["message"]

	// 性质 2：密码正确 + 已停用 → 明确提示，能指导用户下一步
	if !strings.Contains(fmt.Sprint(disabledMsg), "已被禁用") {
		t.Fatalf("密码正确但被禁用时应提示可行动原因，实际 %q", disabledMsg)
	}

	// 性质 1：猜密码不得区分账号是否存在——三者提示必须逐字相同且不含「禁用」
	guesses := []map[string]string{
		{"username": "admin", "password": "wrong-password"}, // 存在但已停用，密码猜错
		{"username": "ghost", "password": "wrong-password"}, // 不存在
		{"username": "ghost", "password": "secret123"},      // 不存在，密码撞对了别人的口令
	}
	for i, in := range guesses {
		w := doJSON(r, "POST", "/api/auth/login", "", in)
		msg := fmt.Sprint(decode(t, w)["message"])
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("第 %d 种猜测应返回 401，实际 %d", i, w.Code)
		}
		if msg != "用户名或密码错误" || strings.Contains(msg, "禁用") {
			t.Fatalf("第 %d 种猜测泄露了账号状态：%q（应为通用提示）", i, msg)
		}
	}
	if strings.Contains(fmt.Sprint(missingMsg), "禁用") {
		t.Fatalf("不存在的账号不应出现禁用字样：%q", missingMsg)
	}
}

// TestResetPasswordEnforcesMinLength locks the security fix that admin
// password resets can no longer downgrade a user to a 1-char brute-forceable
// password.
func TestResetPasswordEnforcesMinLength(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")
	registerUser(t, r, "bob", "secret123")
	adminToken := loginToken(t, r, "admin", "secret123")

	short := doJSON(r, "PUT", "/api/users/2/password", adminToken, map[string]string{"new_password": "a"})
	if short.Code != http.StatusBadRequest {
		t.Fatalf("short reset: HTTP %d, want 400; body=%s", short.Code, short.Body.String())
	}

	long := doJSON(r, "PUT", "/api/users/2/password", adminToken, map[string]string{"new_password": "longpassword"})
	if long.Code != http.StatusOK {
		t.Fatalf("valid reset: HTTP %d, want 200; body=%s", long.Code, long.Body.String())
	}
}

func TestForgotPasswordEnforcesMinLength(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	token := registerUser(t, r, "admin", "secret123")
	questions := map[string]string{
		"question1": "q1", "answer1": "answer1",
		"question2": "q2", "answer2": "answer2",
		"question3": "q3", "answer3": "answer3",
	}
	if got := doJSON(r, http.MethodPost, "/api/security/questions", token, questions).Code; got != http.StatusOK {
		t.Fatalf("set security questions returned %d", got)
	}
	reset := map[string]string{
		"username": "admin", "answer1": "answer1", "answer2": "answer2", "answer3": "answer3", "new_password": "a",
	}
	if got := doJSON(r, http.MethodPost, "/api/security/forgot/reset", "", reset).Code; got != http.StatusBadRequest {
		t.Fatalf("short forgot-password reset returned %d, want 400", got)
	}
}

// TestUserListDoesNotLeakAPIKeys locks the bearer-token suppression fix:
// GetAllUsers no longer returns api_key for every user — the owner reads
// their own key via /auth/me.
func TestUserListDoesNotLeakAPIKeys(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")
	token := loginToken(t, r, "admin", "secret123")

	w := doJSON(r, "GET", "/api/users", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("user list: HTTP %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "api_key") {
		t.Fatalf("user list response leaks api_key: %s", w.Body.String())
	}
}

func TestUploadAndPathTraversal(t *testing.T) {
	r, _, dir := setupTestRouter(t)
	token := registerUser(t, r, "admin", "secret123")

	if got := doUpload(r, "", "image.png", []byte("not authenticated")).Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous upload returned %d, want 401", got)
	}
	if got := doUpload(r, token, "payload.html", []byte("<script>alert(1)</script>")).Code; got != http.StatusBadRequest {
		t.Fatalf("active-content upload returned %d, want 400", got)
	}
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	if got := doUpload(r, token, "safe.png", pngHeader).Code; got != http.StatusOK {
		t.Fatalf("valid PNG upload returned %d, want 200", got)
	}

	// 通用上传仅管理员可用，普通登录用户 403。
	normalToken := registerUser(t, r, "ordinary", "secret123")
	if got := doUpload(r, normalToken, "safe.png", pngHeader).Code; got != http.StatusForbidden {
		t.Fatalf("ordinary user upload returned %d, want 403", got)
	}

	// 后端上限与前端一致：超过 2MiB 拒绝。
	large := make([]byte, (2<<20)+1)
	copy(large, pngHeader)
	if got := doUpload(r, token, "large.png", large).Code; got != http.StatusBadRequest {
		t.Fatalf("oversized upload returned %d, want 400", got)
	}

	// Plant a secret file outside the upload directory.
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0644); err != nil {
		t.Fatal(err)
	}

	// Traversal attempts must not return the secret.
	for _, p := range []string{
		"/uploads/../secret.txt",
		"/uploads/..%2f..%2fsecret.txt",
		"/uploads/....//secret.txt",
	} {
		w := doJSON(r, "GET", p, "", nil)
		if strings.Contains(w.Body.String(), "TOPSECRET") {
			t.Fatalf("path traversal via %q leaked secret", p)
		}
	}
}

func TestAppRoutesUsePublicRateLimiter(t *testing.T) {
	_, db, dir := setupTestRouter(t)
	secret, err := sysconfig.GetConfig(db, "jwt_secret", 0)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(config.Config{
		CORSOrigin: "*",
		RateLimit:  1,
		UploadDir:  filepath.Join(dir, "uploads"),
	}, db, secret)
	// 普通公开接口（如站点配置）仍走严格限流：1 次/分钟。
	if got := doJSON(r, http.MethodGet, "/api/configs/public", "", nil).Code; got != http.StatusOK {
		t.Fatalf("first public config request returned %d", got)
	}
	if got := doJSON(r, http.MethodGet, "/api/configs/public", "", nil).Code; got != http.StatusTooManyRequests {
		t.Fatalf("second public config request returned %d, want 429", got)
	}
	// 二维码图片与匿名报工接口单独放宽：一个车间几十台手机共用一个出口 IP，
	// 集中交班扫码时不能被严格桶挡掉（仍受独立的 300+/分钟上限约束）。
	if got := doJSON(r, http.MethodGet, "/api/qrcode?content=hello", "", nil).Code; got != http.StatusOK {
		t.Fatalf("first QR request returned %d", got)
	}
	if got := doJSON(r, http.MethodGet, "/api/qrcode?content=hello", "", nil).Code; got != http.StatusOK {
		t.Fatalf("second QR request returned %d, want 200 (bulk limiter)", got)
	}
}

// TestSystemConfigsEndpointRequiresAdmin moves /api/configs/system behind the
// admin gate: anonymous callers get 401, regular users 403, admins 200.
func TestSystemConfigsEndpointRequiresAdmin(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	adminTok := registerUser(t, r, "admin", "secret123")
	userTok := registerUser(t, r, "bob", "secret123")

	w := doJSON(r, "GET", "/api/configs/system", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /configs/system = %d, want 401", w.Code)
	}
	w = doJSON(r, "GET", "/api/configs/system", userTok, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("non-admin GET /configs/system = %d, want 403", w.Code)
	}
	w = doJSON(r, "GET", "/api/configs/system", adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET /configs/system = %d, want 200", w.Code)
	}
}

// TestSystemConfigMeta locks the admin metadata endpoint: access control,
// payload shape (type/label/description), DB-backed values, and exclusion of
// internal keys.
func TestSystemConfigMeta(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	adminTok := registerUser(t, r, "admin", "secret123")
	userTok := registerUser(t, r, "bob", "secret123")

	w := doJSON(r, "GET", "/api/configs/meta", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /configs/meta = %d, want 401", w.Code)
	}
	w = doJSON(r, "GET", "/api/configs/meta", userTok, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("non-admin GET /configs/meta = %d, want 403", w.Code)
	}

	w = doJSON(r, "GET", "/api/configs/meta", adminTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin GET /configs/meta = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	items := decode(t, w)["data"].([]interface{})
	var allowReg map[string]interface{}
	for _, it := range items {
		m := it.(map[string]interface{})
		if m["key"] == "jwt_secret" {
			t.Fatalf("meta leaks jwt_secret: %s", w.Body.String())
		}
		if m["key"] == "allow_register" {
			allowReg = m
		}
	}
	if allowReg == nil {
		t.Fatalf("meta missing allow_register: %s", w.Body.String())
	}
	if allowReg["scope"] != "system" || allowReg["type"] != "bool" {
		t.Fatalf("allow_register meta wrong: %v", allowReg)
	}
	if allowReg["value"] != "true" || allowReg["default"] != "true" {
		t.Fatalf("allow_register value/default wrong: %v", allowReg)
	}
	if allowReg["label"] == "" || allowReg["description"] == "" || allowReg["group"] != "access" {
		t.Fatalf("allow_register missing label/description/group: %v", allowReg)
	}
}

// TestUserConfigMeta covers the per-user metadata endpoint: any authenticated
// user sees user-scope configs with the registered default as the effective
// value until they override it.
func TestUserConfigMeta(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	token := registerUser(t, r, "admin", "secret123")

	w := doJSON(r, "GET", "/api/configs/user/meta", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /configs/user/meta = %d, want 401", w.Code)
	}

	w = doJSON(r, "GET", "/api/configs/user/meta", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /configs/user/meta = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	items := decode(t, w)["data"].([]interface{})
	var theme map[string]interface{}
	for _, it := range items {
		m := it.(map[string]interface{})
		if m["key"] == "jwt_secret" {
			t.Fatalf("user meta leaks jwt_secret: %s", w.Body.String())
		}
		if m["key"] == "theme_mode" {
			theme = m
		}
	}
	if theme == nil {
		t.Fatalf("user meta missing theme_mode: %s", w.Body.String())
	}
	if theme["scope"] != "user" || theme["type"] != "select" {
		t.Fatalf("theme_mode meta wrong: %v", theme)
	}
	if theme["value"] != "system" || theme["default"] != "system" {
		t.Fatalf("theme_mode default resolution wrong: %v", theme)
	}
	opts, ok := theme["options"].([]interface{})
	if !ok || len(opts) != 3 {
		t.Fatalf("theme_mode options wrong: %v", theme)
	}
}

// TestConfigListScopesForNonAdmin verifies the merged config list no longer
// leaks non-public system configs to regular users: they see public system
// keys plus their own per-user keys, while admins still see all system keys.
func TestConfigListScopesForNonAdmin(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	adminTok := registerUser(t, r, "admin", "secret123")
	userTok := registerUser(t, r, "bob", "secret123") // id 2

	// Given: a non-public system config and a per-user config owned by bob.
	if err := db.Create(&database.SystemConfig{UserID: 0, Key: "feature_flag", Value: "on", Public: false}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.SystemConfig{UserID: 2, Key: "my_pref", Value: "compact"}).Error; err != nil {
		t.Fatal(err)
	}

	// When/Then: bob gets public system keys + his own keys, not feature_flag.
	w := doJSON(r, "GET", "/api/configs", userTok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /configs = %d", w.Code)
	}
	data := decode(t, w)["data"].(map[string]interface{})
	if _, ok := data["site_title"]; !ok {
		t.Fatalf("non-admin list missing public key site_title: %v", data)
	}
	if _, ok := data["feature_flag"]; ok {
		t.Fatalf("non-admin list leaked non-public system key: %v", data)
	}
	if data["my_pref"] != "compact" {
		t.Fatalf("non-admin list missing own user key: %v", data)
	}

	// When/Then: the admin still sees the non-public system key.
	w = doJSON(r, "GET", "/api/configs", adminTok, nil)
	adminData := decode(t, w)["data"].(map[string]interface{})
	if adminData["feature_flag"] != "on" {
		t.Fatalf("admin list missing non-public system key: %v", adminData)
	}
}

// TestUpdateConfigScopeEnforcement covers the registry-driven write path:
// system keys are admin-only and type-validated, user keys are type-validated
// and stored per-user.
func TestUpdateConfigScopeEnforcement(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	adminTok := registerUser(t, r, "admin", "secret123")
	userTok := registerUser(t, r, "bob", "secret123") // id 2

	// Non-admin writing a system key -> 403.
	w := doJSON(r, "PUT", "/api/configs", userTok, map[string]string{"key": "allow_register", "value": "false"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("non-admin system write = %d, want 403", w.Code)
	}

	// Admin writing an invalid bool -> 400.
	w = doJSON(r, "PUT", "/api/configs", adminTok, map[string]string{"key": "allow_register", "value": "maybe"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid bool write = %d, want 400; body=%s", w.Code, w.Body.String())
	}

	// Admin writing a valid bool -> 200, persisted at user_id=0.
	w = doJSON(r, "PUT", "/api/configs", adminTok, map[string]string{"key": "allow_register", "value": "false"})
	if w.Code != http.StatusOK {
		t.Fatalf("admin bool write = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var row database.SystemConfig
	if err := db.Where("user_id = 0 AND key = ?", "allow_register").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Value != "false" {
		t.Fatalf("allow_register = %q, want false", row.Value)
	}

	// User-scope key with an option outside the select list -> 400.
	w = doJSON(r, "PUT", "/api/configs", userTok, map[string]string{"key": "theme_mode", "value": "neon"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid select write = %d, want 400; body=%s", w.Code, w.Body.String())
	}

	// User-scope key with a valid option -> 200, stored under the caller.
	w = doJSON(r, "PUT", "/api/configs", userTok, map[string]string{"key": "theme_mode", "value": "dark"})
	if w.Code != http.StatusOK {
		t.Fatalf("user config write = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var urow database.SystemConfig
	if err := db.Where("user_id = 2 AND key = ?", "theme_mode").First(&urow).Error; err != nil {
		t.Fatalf("theme_mode not stored per-user: %v", err)
	}
	if urow.Value != "dark" {
		t.Fatalf("theme_mode = %q, want dark", urow.Value)
	}
}

// TestUserConfigIsolation proves two users' overrides of the same user-scope
// key are independent.
func TestUserConfigIsolation(t *testing.T) {
	r, _, _ := setupTestRouter(t)
	adminTok := registerUser(t, r, "admin", "secret123")
	userTok := registerUser(t, r, "bob", "secret123")

	if w := doJSON(r, "PUT", "/api/configs", adminTok, map[string]string{"key": "theme_mode", "value": "dark"}); w.Code != http.StatusOK {
		t.Fatalf("admin theme write = %d", w.Code)
	}
	if w := doJSON(r, "PUT", "/api/configs", userTok, map[string]string{"key": "theme_mode", "value": "light"}); w.Code != http.StatusOK {
		t.Fatalf("bob theme write = %d", w.Code)
	}

	readTheme := func(token string) interface{} {
		w := doJSON(r, "GET", "/api/configs/user/meta", token, nil)
		for _, it := range decode(t, w)["data"].([]interface{}) {
			m := it.(map[string]interface{})
			if m["key"] == "theme_mode" {
				return m["value"]
			}
		}
		return nil
	}
	if v := readTheme(adminTok); v != "dark" {
		t.Fatalf("admin theme_mode = %v, want dark", v)
	}
	if v := readTheme(userTok); v != "light" {
		t.Fatalf("bob theme_mode = %v, want light", v)
	}
}

// TestAdHocConfigWritesCallerScope locks the legacy behavior for unregistered
// keys: they are stored against the caller's user_id and show up in the
// caller's merged config list.
func TestAdHocConfigWritesCallerScope(t *testing.T) {
	r, db, _ := setupTestRouter(t)
	registerUser(t, r, "admin", "secret123")
	userTok := registerUser(t, r, "bob", "secret123") // id 2

	w := doJSON(r, "PUT", "/api/configs", userTok, map[string]string{"key": "custom_note", "value": "hello"})
	if w.Code != http.StatusOK {
		t.Fatalf("ad-hoc write = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var row database.SystemConfig
	if err := db.Where("user_id = 2 AND key = ?", "custom_note").First(&row).Error; err != nil {
		t.Fatalf("ad-hoc key not stored per-user: %v", err)
	}
	if row.Value != "hello" {
		t.Fatalf("custom_note = %q, want hello", row.Value)
	}

	w = doJSON(r, "GET", "/api/configs", userTok, nil)
	if v := decode(t, w)["data"].(map[string]interface{})["custom_note"]; v != "hello" {
		t.Fatalf("ad-hoc key missing from merged list: %v", v)
	}
}

func loginToken(t *testing.T, r http.Handler, username, password string) string {
	t.Helper()
	w := doJSON(r, "POST", "/api/auth/login", "", map[string]string{"username": username, "password": password})
	if w.Code != http.StatusOK {
		t.Fatalf("login %s: status %d", username, w.Code)
	}
	return decode(t, w)["data"].(map[string]interface{})["token"].(string)
}
