package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	// DefaultStartTimeoutSeconds 兼容旧配置：未配置启动超时时使用 60 秒，
	// 避免大库迁移期间端口尚未监听就被守护进程误杀。
	DefaultStartTimeoutSeconds = 60
	DefaultStartTimeout        = DefaultStartTimeoutSeconds * time.Second
)

type Config struct {
	Host                string `json:"host"`
	Port                int    `json:"port"`
	DataDir             string `json:"data_dir"`
	WebDir              string `json:"web_dir"`
	UploadDir           string `json:"upload_dir,omitempty"`
	LogMode             string `json:"log_mode"`
	LogConsole          bool   `json:"log_console"`
	RateLimit           int    `json:"rate_limit"`
	CORSOrigin          string `json:"cors_origin"`
	LogRetentionDays    int    `json:"log_retention_days"`
	DisableStats        bool   `json:"disable_stats"`
	StartTimeoutSeconds int    `json:"start_timeout_seconds,omitempty"`
}

// StartTimeout 返回启动健康检查超时时间；0 表示使用默认值。
func (cfg Config) StartTimeout() time.Duration {
	if cfg.StartTimeoutSeconds <= 0 {
		return DefaultStartTimeout
	}
	return time.Duration(cfg.StartTimeoutSeconds) * time.Second
}

func DefaultConfigPath() string {
	if _, err := os.Stat("worklog.config.json"); err == nil {
		abs, _ := filepath.Abs("worklog.config.json")
		return abs
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "worklog.config.json")
	}
	return "worklog.config.json"
}

func Load(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("读取配置失败：%w（请先运行 worklog setup）", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("配置文件不是有效的 JSON：%w", err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("写入配置失败：%w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("保存配置失败：%w", err)
	}
	return nil
}

func (cfg Config) Validate() error {
	if cfg.StartTimeoutSeconds < 0 {
		return fmt.Errorf("启动健康检查超时不能为负数")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("端口必须在 1–65535 之间")
	}
	if cfg.DataDir == "" || cfg.WebDir == "" {
		return fmt.Errorf("数据目录和前端目录不能为空")
	}
	if cfg.LogMode != "" && cfg.LogMode != "release" && cfg.LogMode != "debug" {
		return fmt.Errorf("日志模式只能是 release 或 debug")
	}
	return nil
}

func (cfg Config) Args() []string {
	if cfg.Host == "" {
		cfg.Host = "0.0.0.0"
	}
	if cfg.LogMode == "" {
		cfg.LogMode = "release"
	}
	if cfg.CORSOrigin == "" {
		cfg.CORSOrigin = "*"
	}
	args := []string{
		"-host", cfg.Host,
		"-port", strconv.Itoa(cfg.Port),
		"-data-dir", cfg.DataDir,
		"-web-dir", cfg.WebDir,
		"-logmode", cfg.LogMode,
		"-log-console=" + strconv.FormatBool(cfg.LogConsole),
		"-rate-limit", strconv.Itoa(cfg.RateLimit),
		"-cors-origin", cfg.CORSOrigin,
		"-log-retention-days", strconv.Itoa(cfg.LogRetentionDays),
	}
	if cfg.UploadDir != "" {
		args = append(args, "-upload-dir", cfg.UploadDir)
	}
	if cfg.DisableStats {
		args = append(args, "-disable-stats")
	}
	return args
}
