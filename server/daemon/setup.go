package daemon

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func RunSetup(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	host := fs.String("host", "0.0.0.0", "监听地址")
	port := fs.Int("port", 8909, "监听端口")
	dataDir := fs.String("data-dir", "./data", "数据目录")
	webDir := fs.String("web-dir", detectWebDir(), "前端目录")
	uploadDir := fs.String("upload-dir", "", "上传目录")
	logMode := fs.String("logmode", "release", "日志模式 release/debug")
	noStart := fs.Bool("no-start", false, "只保存配置，不启动")
	noBrowser := fs.Bool("no-browser", false, "启动后不打开浏览器")
	startTimeout := fs.Int("start-timeout", DefaultStartTimeoutSeconds, "启动健康检查超时（秒）")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	interactive := isTerminal(os.Stdin) && fs.NFlag() == 0
	reader := bufio.NewReader(os.Stdin)
	if interactive {
		fmt.Println("工记交互式配置")
		fmt.Println("直接回车使用方括号里的默认值；配置会保存到 worklog.config.json。")
		fmt.Println()
		*host = prompt(reader, "监听地址", *host)
		*port = promptInt(reader, "监听端口", *port)
		*dataDir = prompt(reader, "数据目录", *dataDir)
		*webDir = prompt(reader, "前端目录", *webDir)
		defaultUpload := filepath.Join(*dataDir, "uploads")
		*uploadDir = prompt(reader, "上传目录", defaultUpload)
		*logMode = prompt(reader, "日志模式（release/debug）", *logMode)
		if !*noStart {
			*noStart = !promptBool(reader, "是否立即后台启动", true)
		}
		if !*noStart && !*noBrowser {
			*noBrowser = !promptBool(reader, "是否现在打开浏览器", true)
		}
	}

	absData, err := filepath.Abs(*dataDir)
	if err != nil {
		return err
	}
	absWeb, err := filepath.Abs(*webDir)
	if err != nil {
		return err
	}
	if *uploadDir == "" {
		*uploadDir = filepath.Join(absData, "uploads")
	}
	absUpload, err := filepath.Abs(*uploadDir)
	if err != nil {
		return err
	}
	cfg := Config{
		Host: strings.TrimSpace(*host), Port: *port, DataDir: absData, WebDir: absWeb,
		UploadDir: absUpload, LogMode: strings.TrimSpace(*logMode), LogConsole: false,
		RateLimit: 20, CORSOrigin: "*", LogRetentionDays: 30,
		StartTimeoutSeconds: *startTimeout,
	}
	if cfg.Host == "" {
		cfg.Host = "0.0.0.0"
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return fmt.Errorf("创建数据目录失败：%w", err)
	}
	configPath := DefaultConfigPath()
	if err := Save(configPath, cfg); err != nil {
		return err
	}

	fmt.Println()
	fmt.Println("配置已保存：", configPath)
	fmt.Printf("  监听地址：%s\n", cfg.Host)
	fmt.Printf("  访问地址：http://%s:%d\n", displayHost(cfg.Host), cfg.Port)
	fmt.Printf("  数据目录：%s\n", cfg.DataDir)
	fmt.Printf("  前端目录：%s\n", cfg.WebDir)
	fmt.Printf("  上传目录：%s\n", cfg.UploadDir)
	fmt.Printf("  启动健康检查超时：%s\n", cfg.StartTimeout())
	if *noStart {
		fmt.Println("\n尚未启动。以后运行：worklog start")
		return nil
	}
	if err := Start(configPath); err != nil {
		return err
	}
	if !*noBrowser {
		_ = OpenBrowser(cfg)
	}
	return nil
}

func detectWebDir() string {
	for _, dir := range []string{"./www", "./", "./ui", "./static/dist"} {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err == nil {
			return dir
		}
	}
	return "./www"
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func prompt(reader *bufio.Reader, label, def string) string {
	if def == "" {
		fmt.Printf("%s: ", label)
	} else {
		fmt.Printf("%s [%s]: ", label, def)
	}
	text, err := reader.ReadString('\n')
	if err != nil && strings.TrimSpace(text) == "" {
		return def
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return def
	}
	return text
}

func promptInt(reader *bufio.Reader, label string, def int) int {
	for {
		text := prompt(reader, label, strconv.Itoa(def))
		value, err := strconv.Atoi(text)
		if err == nil && value >= 1 && value <= 65535 {
			return value
		}
		fmt.Println("请输入 1–65535 之间的端口。")
	}
}

func promptBool(reader *bufio.Reader, label string, def bool) bool {
	defText := "N"
	hint := "y/N"
	if def {
		defText = "Y"
		hint = "Y/n"
	}
	for {
		text := strings.ToLower(prompt(reader, fmt.Sprintf("%s（%s，回车默认 %s）", label, hint, defText), ""))
		switch text {
		case "y", "yes", "是":
			return true
		case "n", "no", "否":
			return false
		case "":
			return def
		default:
			fmt.Println("请输入 y 或 n。")
		}
	}
}
