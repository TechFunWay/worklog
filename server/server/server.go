package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"smallgo/server/apps"
	"smallgo/server/audit"
	"smallgo/server/config"
	"smallgo/server/database"
	"smallgo/server/logger"
	"smallgo/server/middleware"
	"smallgo/server/realtime"
	"smallgo/server/response"
	"smallgo/server/scheduler"
	"smallgo/server/security"
	"smallgo/server/stats"
	"smallgo/server/sysconfig"
	"smallgo/server/upload"
	"smallgo/server/user"
	"smallgo/server/version"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func Start() {
	cfg := config.C

	if cfg.ShowHelp {
		config.PrintHelp()
		os.Exit(0)
	}

	if cfg.ShowVersion {
		version.PrintVersion()
		os.Exit(0)
	}

	if cfg.ResetAdminPassword {
		db, err := database.InitDB(cfg.DBPath)
		if err != nil {
			fmt.Printf("连接数据库失败: %v\n", err)
			os.Exit(1)
		}
		defer database.CloseDB(db)

		if err := user.ResetAdminPassword(db); err != nil {
			fmt.Printf("重置管理员密码失败: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	if cfg.LogMode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	if err := logger.Init(cfg.LogDir, cfg.LogRetentionDays, cfg.LogConsole); err != nil {
		fmt.Printf("初始化日志失败: %v\n", err)
		os.Exit(1)
	}
	defer logger.Close()

	db, err := database.InitDB(cfg.DBPath)
	if err != nil {
		fmt.Printf("连接数据库失败: %v\n", err)
		os.Exit(1)
	}
	defer database.CloseDB(db)

	if err := database.AutoMigrate(db); err != nil {
		fmt.Printf("数据库结构迁移失败: %v\n", err)
		os.Exit(1)
	}

	if err := database.RunUpgrades(db, version.Version, database.Upgrades); err != nil {
		fmt.Printf("执行数据升级失败: %v\n", err)
		os.Exit(1)
	}

	// 幂等兜底：版本号是 dev 或升级记录已存在时 RunUpgrades 可能跳过 0.8.1 的
	// 超级管理员迁移，这里再确保一次（已有超级管理员时无操作）。
	if err := user.EnsureSuperAdmin(db); err != nil {
		fmt.Printf("超级管理员升级失败: %v\n", err)
		os.Exit(1)
	}

	if err := apps.MigrateAll(db); err != nil {
		fmt.Printf("应用数据迁移失败: %v\n", err)
		os.Exit(1)
	}

	if err := sysconfig.InitDefaultConfigs(db); err != nil {
		fmt.Printf("初始化默认配置失败: %v\n", err)
		os.Exit(1)
	}

	logger.SetRetentionFunc(func() int {
		val, err := sysconfig.GetConfig(db, "log_retention_days", 0)
		if err != nil || val == "" {
			return cfg.LogRetentionDays
		}
		if days, err := strconv.Atoi(val); err == nil {
			return days
		}
		return cfg.LogRetentionDays
	})
	// Keep database-backed operation history aligned with the administrator's
	// log retention policy. The job is registered before scheduler.Start.
	audit.RegisterCleanup(db)

	jwtSecret, err := sysconfig.GetConfig(db, "jwt_secret", 0)
	if err != nil || jwtSecret == "" {
		fmt.Println("读取 JWT 密钥失败")
		os.Exit(1)
	}

	// 直连与飞牛网关使用独立路由/前端，避免 API 路径与鉴权边界重叠。
	directCfg := cfg
	directCfg.FnOSApp = false
	directCfg.GatewaySocket = ""
	directCfg.GatewayPrefix = ""
	directCfg.GatewayWebDir = ""
	directRouter := NewRouter(directCfg, db, jwtSecret)
	var gatewayRouter *gin.Engine
	if cfg.FnOSApp {
		gatewayCfg := cfg
		if gatewayCfg.GatewayWebDir == "" {
			gatewayCfg.GatewayWebDir = gatewayCfg.WebDir
		}
		gatewayCfg.WebDir = gatewayCfg.GatewayWebDir
		gatewayRouter = NewRouter(gatewayCfg, db, jwtSecret)
	}

	// 匿名使用统计心跳：-disable-stats / DISABLE_STATS=1 可完全退出，
	// 运行时也可由管理员通过 stats_enabled 配置关闭。
	if !cfg.DisableStats {
		deviceType := "docker"
		if cfg.FnOSApp {
			deviceType = "fnos"
		}
		stats.Start(version.AppID, version.Version, deviceType, cfg.DataDir)
		defer stats.Stop()
	}

	// Start background jobs registered by the framework or apps.
	sched := scheduler.Start()
	defer sched.Stop()

	logger.Info("========================================")
	logger.Info("  %s %s", version.AppName, version.Version)
	logger.Info("========================================")
	// 启动信息必须**看得见**：用户双击 / 直接运行二进制时，如果窗口里一个字都没有，
	// 会以为程序没启动、反复双击（2026-12-02 Windows 用户实测反馈）。
	// 这里在「没开 -log-console」时，把这段关键信息额外打到终端；Docker 与飞牛
	// 也照样有输出，不影响文件日志。
	if !cfg.LogConsole {
		fmt.Printf("========================================\n")
		fmt.Printf("  %s %s\n", version.AppName, version.Version)
		fmt.Printf("========================================\n")
		fmt.Printf("  Data Dir:    %s\n", cfg.DataDir)
		fmt.Printf("  Web Dir:     %s\n", cfg.WebDir)
		fmt.Printf("  访问地址:    http://localhost:%d\n", cfg.Port)
		fmt.Printf("========================================\n")
		fmt.Printf("服务已启动，请用浏览器打开上面的地址。关闭本窗口即停止服务。\n")
	}
	logger.Info("  Data Dir:    %s", cfg.DataDir)
	logger.Info("  Database:    %s", cfg.DBPath)
	logger.Info("  Web Dir:     %s", cfg.WebDir)
	logger.Info("  Upload Dir:  %s", cfg.UploadDir)
	if cfg.FnOSApp {
		logger.Info("  Gateway:     %s", cfg.GatewayPrefix)
		logger.Info("  Socket:      %s", cfg.GatewaySocket)
		logger.Info("  Access URL:  http://localhost:%d", cfg.Port)
	} else {
		logger.Info("  Access URL:  http://localhost:%d", cfg.Port)
	}
	if cfg.RateLimit > 0 {
		logger.Info("  Rate Limit:  %d req/min per IP", cfg.RateLimit)
	}
	logger.Info("========================================")

	listeners, err := listen(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "监听端口 %d 失败: %v\n", cfg.Port, err)
		logger.Error("Failed to listen: %v", err)
		os.Exit(1)
	}
	for _, listener := range listeners {
		defer listener.Listener.Close()
	}
	if cfg.FnOSApp {
		defer os.Remove(cfg.GatewaySocket)
	}

	servers := make([]*http.Server, 0, len(listeners))
	for _, listener := range listeners {
		var handler http.Handler = directRouter
		if listener.IsFnOSGateway {
			handler = gatewayRouter
		} else {
			handler = newDirectHandler(directRouter, cfg)
		}
		srv := newHTTPServer(handler, listener.IsFnOSGateway)
		servers = append(servers, srv)
		go func(srv *http.Server, listener net.Listener) {
			if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
				fmt.Fprintf(os.Stderr, "服务运行出错: %v\n", err)
				logger.Error("Server error: %v", err)
				os.Exit(1)
			}
		}(srv, listener.Listener)
	}

	printStartupBanner(cfg)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("Server forced to shutdown: %v", err)
		}
	}

	apps.ShutdownAll()

	logger.Info("Server exited")
}

// printStartupBanner 在端口监听成功后往终端打一段固定的简洁中文信息。
// 运行期日志（请求、统计、后台任务）一律只写文件，终端不再输出别的内容，
// 让 make dev / 前台运行时始终能看到访问地址又不被日志刷屏。
func printStartupBanner(cfg config.Config) {
	fmt.Println()
	fmt.Printf("  工记 WorkLog %s 已启动\n", version.Version)
	if cfg.FnOSApp {
		fmt.Printf("  网关路径:  %s\n", cfg.GatewayPrefix)
		fmt.Printf("  直连地址:  http://localhost:%d\n", cfg.Port)
	} else {
		fmt.Printf("  访问地址:  http://localhost:%d\n", cfg.Port)
	}
	fmt.Printf("  数据目录:  %s\n", cfg.DataDir)
	fmt.Printf("  前端目录:  %s\n", cfg.WebDir)
	if !config.WebDirReady(cfg.WebDir) {
		logger.Warn("前端目录不可用: %s（需同时包含 index.html 和 assets）", cfg.WebDir)
		if !cfg.LogConsole {
			fmt.Println("  ⚠️ 前端目录不可用，浏览器打开可能显示 404。")
			fmt.Printf("     请确认目录下同时有 index.html 和 assets：%s\n", cfg.WebDir)
			fmt.Println("     本机压缩包通常使用：-web-dir ./static/dist")
		}
	}
	fmt.Printf("  文件日志:  %s\n", cfg.LogDir)
	fmt.Println("  停止服务:  按 Ctrl+C")
	fmt.Println()
}

// newDirectHandler 剥离飞牛身份头；直连页面与 API 由独立 directRouter 提供。
func newDirectHandler(handler http.Handler, cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name := range r.Header {
			if strings.HasPrefix(strings.ToLower(name), "x-trim-") {
				r.Header.Del(name)
			}
		}
		handler.ServeHTTP(w, r)
	})
}

type listenerBinding struct {
	Listener      net.Listener
	IsFnOSGateway bool
}

func newHTTPServer(handler http.Handler, fnOSGateway bool) *http.Server {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if fnOSGateway {
		srv.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
			return middleware.MarkFnOSGateway(ctx)
		}
	}
	return srv
}

// restoreWriteGate 在数据库恢复期间关闭写入口，并等待已经进入写处理器的请求
// 结束。读请求、SSE 与恢复接口自身不受影响，避免健康检查和长连接被恢复流程
// 卡死。
type restoreWriteGate struct {
	mu       sync.Mutex
	active   bool
	inFlight sync.WaitGroup
}

var appRestoreWriteGate restoreWriteGate

// RestoreWriteGate 返回全局恢复写入门禁中间件。NewRouter 会在所有路由之前
// 安装它，确保业务写请求和框架写请求走同一道门。
func RestoreWriteGate() gin.HandlerFunc { return appRestoreWriteGate.middleware() }

// BeginRestore 打开写门禁并等待在途写请求排空。调用方必须在恢复流程结束后
// 调用 EndRestore；重复开启会返回错误。
func BeginRestore() error { return appRestoreWriteGate.begin() }

// EndRestore 重新允许写请求。
func EndRestore() { appRestoreWriteGate.end() }

func (g *restoreWriteGate) middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isDatabaseWrite(c.Request.Method) || isRestoreRequestPath(c.Request.URL.Path) || isSSERequestPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		g.mu.Lock()
		if g.active {
			g.mu.Unlock()
			response.Error(c, http.StatusServiceUnavailable, http.StatusServiceUnavailable, "服务正在恢复数据库，请稍后重试")
			c.Abort()
			return
		}
		g.inFlight.Add(1)
		g.mu.Unlock()
		defer g.inFlight.Done()
		c.Next()
	}
}

func (g *restoreWriteGate) begin() error {
	g.mu.Lock()
	if g.active {
		g.mu.Unlock()
		return fmt.Errorf("restore already in progress")
	}
	// 先关门再等待，保证等待期间不会再有新写请求进入。
	g.active = true
	g.mu.Unlock()
	g.inFlight.Wait()
	return nil
}

func (g *restoreWriteGate) end() {
	g.mu.Lock()
	g.active = false
	g.mu.Unlock()
}

func isDatabaseWrite(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isRestoreRequestPath(path string) bool {
	return strings.HasSuffix(strings.TrimSuffix(path, "/"), "/api/worklog/import/db")
}

func isSSERequestPath(path string) bool {
	return strings.HasSuffix(strings.TrimSuffix(path, "/"), "/api/realtime")
}

func listen(cfg config.Config) ([]listenerBinding, error) {
	// 监听地址可配，但默认必须与历史 `:port` 完全一致：空值与 0.0.0.0 都走通配监听，
	// 保持双栈（IPv6 上收 IPv4-mapped），不能被 `net.JoinHostPort("0.0.0.0", …)` 悄悄收成 IPv4。
	host := strings.TrimSpace(cfg.Host)
	tcpAddr := fmt.Sprintf(":%d", cfg.Port)
	if host != "" && host != "0.0.0.0" && host != "::" {
		tcpAddr = net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	}
	tcpListener, err := net.Listen("tcp", tcpAddr)
	if err != nil {
		return nil, err
	}
	listeners := []listenerBinding{{Listener: tcpListener}}
	if !cfg.FnOSApp {
		return listeners, nil
	}
	if cfg.GatewaySocket == "" {
		tcpListener.Close()
		return nil, fmt.Errorf("-fnos-app requires -gateway-socket")
	}
	if !strings.HasPrefix(cfg.GatewayPrefix, "/app/") {
		tcpListener.Close()
		return nil, fmt.Errorf("-gateway-prefix must begin with /app/")
	}
	if err := os.MkdirAll(filepath.Dir(cfg.GatewaySocket), 0755); err != nil {
		tcpListener.Close()
		return nil, fmt.Errorf("create gateway socket directory: %w", err)
	}
	if err := os.Remove(cfg.GatewaySocket); err != nil && !os.IsNotExist(err) {
		tcpListener.Close()
		return nil, fmt.Errorf("remove stale gateway socket: %w", err)
	}
	listener, err := net.Listen("unix", cfg.GatewaySocket)
	if err != nil {
		tcpListener.Close()
		return nil, fmt.Errorf("listen on gateway socket: %w", err)
	}
	return append(listeners, listenerBinding{Listener: listener, IsFnOSGateway: true}), nil
}

// NewRouter builds the full API router (all middleware, routes and registered
// apps) without starting an HTTP listener. Start uses it in production; tests
// use it to exercise the API against an in-memory database.
func NewRouter(cfg config.Config, db *gorm.DB, jwtSecret string) *gin.Engine {
	r := gin.New()
	// 不信任任何客户端自带的转发头：gin 默认把 0.0.0.0/0 当可信代理，
	// 于是任何人换一个 X-Forwarded-For 就能让限流按“新 IP”重新计数（登录爆破无限次），
	// 审计日志里的 IP 也会被伪造。设为 nil 后 TCP 直连一律取真实连接地址。
	// 飞牛统一网关走 Unix socket，gin 对 Unix 监听恒信任（见 gin ClientIP 实现），
	// 网关注入的真实客户端 IP 头照常生效，不受这一行影响。
	// 若以后自建反向代理，应改为显式白名单（SetTrustedProxies([]string{"127.0.0.1"})）。
	if err := r.SetTrustedProxies(nil); err != nil {
		logger.Error("设置可信代理失败，转发头将不被信任: %v", err)
	}
	r.Use(middleware.Logger())
	r.Use(gin.Recovery())
	r.Use(middleware.CORS(cfg.CORSOrigin))
	r.Use(middleware.SecurityHeaders())
	r.Use(middleware.LimitJSONBody(1 << 20))
	r.Use(RestoreWriteGate())

	// gatewayPrefix 是网关部署下的应用路径前缀，作为应用自有会话 cookie 的
	// Path；非网关部署为空串，cookie 相关逻辑全部跳过（直连端口行为不变）。
	gatewayPrefix := ""
	appGroup := r.Group("")
	if cfg.FnOSApp {
		gatewayPrefix = strings.TrimSuffix(cfg.GatewayPrefix, "/")
		appGroup = r.Group(gatewayPrefix)
	}
	api := appGroup.Group("/api")

	api.GET("/version", func(c *gin.Context) {
		response.Success(c, version.GetVersion())
	})

	// Readiness probe for Docker, NAS health checks and uptime monitors. A
	// lightweight process-only probe cannot detect a closed or replaced SQLite
	// handle, so the canonical health endpoint must verify the database too.
	api.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		sqlDB, err := db.DB()
		if err == nil {
			var one int
			err = sqlDB.QueryRowContext(ctx, "SELECT 1").Scan(&one)
		}
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, http.StatusServiceUnavailable, "数据库不可用")
			return
		}
		response.Success(c, gin.H{
			"status":  "ok",
			"version": version.Version,
			"time":    time.Now().Format(time.RFC3339),
		})
	})

	// Rate limiter for public endpoints
	var publicLimiter gin.HandlerFunc
	// 匿名报工接口单独放宽：一个车间几十台手机共用一个出口 IP，集中交班时
	// 会瞬间超过全局公开接口的 20 次/分，正常报工不能被当成刷接口挡掉。
	// 报工码本身是 32 位随机令牌，配合每 IP 每分钟 300~1200 次的上限已足够。
	entryLimiter := middleware.LimitRequests(nil)
	if cfg.RateLimit > 0 {
		rl := middleware.NewRateLimiter(cfg.RateLimit, 1*time.Minute)
		publicLimiter = middleware.LimitRequests(rl)
		entryRate := cfg.RateLimit * 20
		if entryRate < 300 {
			entryRate = 300
		}
		if entryRate > 1200 {
			entryRate = 1200
		}
		entryLimiter = middleware.LimitRequests(middleware.NewRateLimiter(entryRate, 1*time.Minute))
	} else {
		publicLimiter = middleware.LimitRequests(nil)
	}

	// Auth route groups shared by all features.
	publicGroup := api.Group("")
	publicGroup.Use(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.Contains(path, "/api/worklog/public/") || strings.HasSuffix(path, "/api/qrcode") {
			entryLimiter(c)
			return
		}
		publicLimiter(c)
	})
	optionalAuthGroup := api.Group("")
	optionalAuthGroup.Use(middleware.OptionalAuth(jwtSecret, db))
	authGroup := api.Group("")
	authGroup.Use(middleware.RequireAuth(jwtSecret, db))
	authGroup.Use(audit.MutationLogger(db))
	adminGroup := api.Group("")
	adminGroup.Use(middleware.RequireAuth(jwtSecret, db))
	adminGroup.Use(middleware.RequireAdmin())
	adminGroup.Use(audit.MutationLogger(db))

	// Config: public read is rate-limited; user config read & write require
	// auth; system config read & metadata require admin.
	sysconfig.RegisterRoutes(publicGroup, authGroup, adminGroup, db)

	// Security questions: forgot-password flow is public (rate limited); managing
	// one's own questions requires auth.
	security.RegisterRoutes(publicGroup, authGroup, db)

	// 通用上传当前只用于管理员更换应用图标：限制为管理员，避免任意
	// 登录用户往共享上传目录写文件。上传内容仍可通过 URL 嵌入公共页面。
	adminGroup.POST("/upload", upload.HandleUpload(cfg.UploadDir))
	appGroup.GET("/uploads/*filepath", upload.ServeUpload(cfg.UploadDir))

	user.RegisterRoutes(publicGroup, optionalAuthGroup, authGroup, adminGroup, db, cfg.FnOSApp, gatewayPrefix)

	// 复用匿名统计通道发送一次 donate_support 事件。
	stats.RegisterRoutes(authGroup, db)

	// Server-Sent Events stream for the default realtime broker. Apps push
	// live updates via realtime.Publish; browsers subscribe at /api/realtime.
	authGroup.GET("/realtime", realtime.Handler())

	// Admin operation log (browse + CSV export).
	audit.RegisterRoutes(adminGroup, db)

	// Admin upgrade history: every applied one-off data migration, newest first.
	adminGroup.GET("/upgrade-history", func(c *gin.Context) {
		records, err := database.ListUpgradeRecords(db)
		if err != nil {
			response.ErrorInternal(c, "读取升级历史失败")
			return
		}
		response.Success(c, records)
	})

	// Register apps from the registry (includes the qrcode example app).
	apps.SetupAll(publicGroup, db)
	apps.SetupProtectedAll(authGroup, adminGroup, db)

	if cfg.WebDir != "" {
		appGroup.Static("/assets", cfg.WebDir+"/assets")
		appGroup.Static("/models", cfg.WebDir+"/models")
		// 首屏主题脚本（防闪白）：入口页以 <script src> 引用，必须显式放行，
		// 否则会落到 NoRoute 被 SPA 入口 HTML 顶替，浏览器按 MIME 拒绝执行。
		appGroup.StaticFile("/theme-init.js", cfg.WebDir+"/theme-init.js")
		appGroup.StaticFile("/favicon.ico", cfg.WebDir+"/favicon.ico")
		appGroup.StaticFile("/favicon.svg", cfg.WebDir+"/favicon.svg")
		appGroup.StaticFile("/favicon-16.png", cfg.WebDir+"/favicon-16.png")
		appGroup.StaticFile("/favicon-32.png", cfg.WebDir+"/favicon-32.png")
		appGroup.StaticFile("/favicon-192.png", cfg.WebDir+"/favicon-192.png")
		appGroup.StaticFile("/favicon-512.png", cfg.WebDir+"/favicon-512.png")
		appGroup.StaticFile("/apple-touch-icon.png", cfg.WebDir+"/apple-touch-icon.png")
		appGroup.GET("/manifest.webmanifest", func(c *gin.Context) {
			c.Header("Content-Type", "application/manifest+json")
			c.File(cfg.WebDir + "/manifest.webmanifest")
		})
		r.NoRoute(func(c *gin.Context) {
			requestPath := c.Request.URL.Path
			apiPrefix := "/api"
			if cfg.FnOSApp {
				apiPrefix = strings.TrimSuffix(cfg.GatewayPrefix, "/") + "/api"
			}
			if requestPath == apiPrefix || strings.HasPrefix(requestPath, apiPrefix+"/") {
				c.Status(http.StatusNotFound)
				return
			}
			if !cfg.FnOSApp && (c.Request.URL.Path == "/app" || strings.HasPrefix(c.Request.URL.Path, "/app/") || c.Request.URL.Path == "/fnos-entry.html") {
				c.Status(http.StatusNotFound)
				return
			}
			if !cfg.FnOSApp || c.Request.URL.Path == strings.TrimSuffix(cfg.GatewayPrefix, "/") || strings.HasPrefix(c.Request.URL.Path, strings.TrimSuffix(cfg.GatewayPrefix, "/")+"/") {
				serveSPA(c, cfg)
				return
			}
			c.Status(http.StatusNotFound)
		})
	}

	return r
}

// serveSPA 返回 SPA 入口 HTML，并把 __FNOS_GATEWAY_FLAG__ 替换成「这次文档
// 请求是不是从飞牛网关 socket 进来的」：只有服务端知道答案（两条监听器分别
// 是网关 socket 与直连端口），而前端必须知道——网关域上不能带应用自己的
// Authorization，会被接入层当成无效会话 token 直接拒掉（200 "invalid token"，
// 请求到不了应用），见 web/src/utils/gateway.ts。占位符写在入口页的
// <meta name="fnos-gateway" content="__FNOS_GATEWAY_FLAG__"> 里，前端读 meta
// 而不是内联脚本——安全头 CSP 的 script-src 'self' 会拦掉内联脚本。
func serveSPA(c *gin.Context, cfg config.Config) {
	data, err := os.ReadFile(filepath.Join(cfg.WebDir, "index.html"))
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	page := strings.ReplaceAll(string(data), "__FNOS_GATEWAY_FLAG__", strconv.FormatBool(middleware.OnFnOSGateway(c.Request.Context())))
	// index.html must revalidate on every load: hashed asset filenames handle
	// long-term caching, so the entry must never be cached or phones keep
	// running a stale bundle after an upgrade.
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}
