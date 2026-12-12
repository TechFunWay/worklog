package sysconfig

import (
	"fmt"
	"sort"
	"strconv"
)

// Scope identifies who a config belongs to: the whole installation (system,
// admin-managed) or an individual user.
type Scope string

const (
	ScopeSystem Scope = "system"
	ScopeUser   Scope = "user"
)

// ValueType describes the syntax of a config value for validation and UI
// rendering.
type ValueType string

const (
	TypeString ValueType = "string"
	TypeBool   ValueType = "bool"
	TypeInt    ValueType = "int"
	TypeSelect ValueType = "select"
)

// ConfigDef is the static definition of a registered config key.
type ConfigDef struct {
	Key         string
	Scope       Scope
	Type        ValueType
	Default     string
	Public      bool
	Internal    bool
	Group       string
	Label       string
	Description string
	Options     []string
}

var configRegistry = map[string]ConfigDef{}

// RegisterConfig adds a config definition. It panics on duplicate keys —
// registration happens in init() so a duplicate is a programming error that
// must surface immediately.
func RegisterConfig(def ConfigDef) {
	if _, exists := configRegistry[def.Key]; exists {
		panic(fmt.Sprintf("sysconfig: duplicate config key %q", def.Key))
	}
	configRegistry[def.Key] = def
}

// ListConfigs returns all registered definitions for a scope, sorted by key
// for deterministic output.
func ListConfigs(scope Scope) []ConfigDef {
	defs := make([]ConfigDef, 0)
	for _, def := range configRegistry {
		if def.Scope == scope {
			defs = append(defs, def)
		}
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Key < defs[j].Key })
	return defs
}

// GetConfigDef returns the registered definition for a key.
func GetConfigDef(key string) (ConfigDef, bool) {
	def, ok := configRegistry[key]
	return def, ok
}

// isInternalKey reports whether a key is registered as internal-only (never
// exposed through any API listing, never writable via the config API).
func isInternalKey(key string) bool {
	def, ok := configRegistry[key]
	return ok && def.Internal
}

// Validate checks a raw value against the definition's type. Booleans accept
// only "true"/"false" (consumers compare against those exact strings);
// selects accept only one of the declared options.
func Validate(def ConfigDef, value string) error {
	switch def.Type {
	case TypeBool:
		if value != "true" && value != "false" {
			return fmt.Errorf("config %q must be \"true\" or \"false\"", def.Key)
		}
	case TypeInt:
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("config %q must be an integer", def.Key)
		}
		switch def.Key {
		case "log_retention_days":
			if parsed < 0 {
				return fmt.Errorf("config %q must be greater than or equal to 0", def.Key)
			}
		case "login_expiry_days":
			if parsed < 1 || parsed > 365 {
				return fmt.Errorf("config %q must be between 1 and 365", def.Key)
			}
		}
	case TypeSelect:
		for _, opt := range def.Options {
			if value == opt {
				return nil
			}
		}
		return fmt.Errorf("config %q must be one of %v", def.Key, def.Options)
	}
	return nil
}

func init() {
	RegisterConfig(ConfigDef{
		Key: "site_title", Scope: ScopeSystem, Type: TypeString,
		Default: "工记", Public: true,
		Group: "general", Label: "站点标题",
		Description: "显示在浏览器标题和页面头部的站点名称",
	})
	RegisterConfig(ConfigDef{
		Key: "site_description", Scope: ScopeSystem, Type: TypeString,
		Default: "按天/按时/计件记工，工资自动算", Public: true,
		Group: "general", Label: "站点描述",
		Description: "站点的简短介绍",
	})
	RegisterConfig(ConfigDef{
		Key: "site_icon", Scope: ScopeSystem, Type: TypeString,
		Default: "", Public: true,
		Group: "general", Label: "应用图标",
		Description: "自定义应用图标，留空使用默认图标；上传后侧栏、登录页与浏览器标签页同步使用",
	})
	RegisterConfig(ConfigDef{
		Key: "allow_register", Scope: ScopeSystem, Type: TypeBool,
		Default: "true", Public: true,
		Group: "access", Label: "允许注册",
		Description: "允许新用户创建账号",
	})
	RegisterConfig(ConfigDef{
		Key: "require_login", Scope: ScopeSystem, Type: TypeBool,
		Default: "true", Public: true,
		Group: "access", Label: "需要登录",
		Description: "要求访客登录后才能使用应用",
	})
	RegisterConfig(ConfigDef{
		Key: "jwt_secret", Scope: ScopeSystem, Type: TypeString,
		Internal: true,
		Group:    "internal", Label: "JWT Secret",
		Description: "Secret used to sign session tokens (auto-generated)",
	})
	RegisterConfig(ConfigDef{
		Key: "theme_mode", Scope: ScopeUser, Type: TypeSelect,
		Default: "system", Options: []string{"system", "light", "dark"},
		Group: "appearance", Label: "主题模式",
		Description: "界面配色方案",
	})
	RegisterConfig(ConfigDef{
		Key: "log_retention_days", Scope: ScopeSystem, Type: TypeInt,
		Default: "30",
		Group:   "system", Label: "日志保留天数",
		Description: "运行日志自动清理的保留天数，0 表示永久保留",
	})
	RegisterConfig(ConfigDef{
		Key: "login_expiry_days", Scope: ScopeSystem, Type: TypeInt,
		Default: "7", Public: true,
		Group: "access", Label: "登录有效期（天）",
		Description: "登录令牌的有效天数，1-365，修改后需重新登录生效",
	})
}
