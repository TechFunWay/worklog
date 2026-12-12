// pii.go — 工人敏感信息（身份证号、银行卡号）的加密存储与脱敏。
//
// 这两个字段都是选填：不填不影响任何功能。填了就必须按敏感信息处理：
//   - 落库前 AES-256-GCM 加密，密钥保存在 system_configs（internal，绝不外发）；
//   - 列表与详情接口只下发掩码（身份证前6后4、银行卡后4），完整值只给老板/管理员；
//   - 任何日志、导出默认不带明文，导出「工资表（含卡号）」需显式请求且有权限。
package worklog

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"smallgo/server/database"
	"smallgo/server/sysconfig"
)

const piiKeyConfigKey = "worklog.pii_key"

func init() {
	sysconfig.RegisterConfig(sysconfig.ConfigDef{
		Key: piiKeyConfigKey, Scope: sysconfig.ScopeSystem, Type: sysconfig.TypeString,
		Internal: true, Group: "internal", Label: "敏感信息加密密钥",
		Description: "工人身份证/银行卡的加密密钥，自动生成，切勿泄露；丢失后已存数据无法解密",
	})
}

// getPIIKey 取（或首次生成）32 字节密钥。密钥只在服务端使用，任何接口都不下发。
//
// 首次初始化使用 (user_id, key) 唯一索引上的 UPSERT DO NOTHING：并发调用者
// 只有一个能插入候选密钥，其余调用者随后读取同一个赢家值。已经存在的非空
// 值必须合法，否则直接报错，绝不能静默换钥导致历史密文无法解密。
func getPIIKey(db *gorm.DB) ([]byte, error) {
	s, err := sysconfig.GetConfig(db, piiKeyConfigKey, 0)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if s != "" {
		return decodePIIKey(s)
	}

	buf := make([]byte, 32)
	if _, e := rand.Read(buf); e != nil {
		return nil, e
	}
	val := base64.StdEncoding.EncodeToString(buf)

	// 唯一索引保证并发初始化只有一个赢家；DO NOTHING 也保证不会覆盖
	// 另一个调用者已经写入的合法密钥。
	row := database.SystemConfig{UserID: 0, Key: piiKeyConfigKey, Value: val}
	if e := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; e != nil {
		return nil, e
	}

	// 无论本调用是否插入成功，都以数据库里的最终值为准。
	stored, e := sysconfig.GetConfig(db, piiKeyConfigKey, 0)
	if e != nil {
		return nil, e
	}
	if stored == "" {
		// 兼容历史上手工留下的空值行：只在仍为空时条件更新，避免并发
		// 初始化互相覆盖。更新后再次读取，保证返回值与落库值一致。
		if e := db.Model(&database.SystemConfig{}).
			Where("user_id = ? AND key = ? AND value = ?", 0, piiKeyConfigKey, "").
			Update("value", val).Error; e != nil {
			return nil, e
		}
		stored, e = sysconfig.GetConfig(db, piiKeyConfigKey, 0)
		if e != nil {
			return nil, e
		}
	}
	return decodePIIKey(stored)
}

func decodePIIKey(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("PII 密钥配置非法：必须是 32 字节的 Base64 值")
	}
	return b, nil
}

func piiEncrypt(db *gorm.DB, plain string) (string, error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return "", nil
	}
	key, err := getPIIKey(db)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func piiDecrypt(db *gorm.DB, enc string) (string, error) {
	if strings.TrimSpace(enc) == "" {
		return "", nil
	}
	key, err := getPIIKey(db)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", fmt.Errorf("密文格式错误")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("密文长度不足")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("解密失败")
	}
	return string(plain), nil
}

// maskIDCard 身份证脱敏：保留前 6 后 4，中间打码（够核对、不足以复原）。
func maskIDCard(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 10 {
		return strings.Repeat("*", len(r))
	}
	return string(r[:6]) + strings.Repeat("*", len(r)-10) + string(r[len(r)-4:])
}

// maskBankCard 银行卡脱敏：只保留后 4 位。
func maskBankCard(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 4 {
		return strings.Repeat("*", len(r))
	}
	return "**** **** **** " + string(r[len(r)-4:])
}

var (
	bankCardRe = regexp.MustCompile(`^\d{12,19}$`)
	idCardRe   = regexp.MustCompile(`^\d{17}[\dXx]$`)
)

// normalizeBankCard 去掉空格与短横线，返回纯数字。
func normalizeBankCard(s string) string {
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	return strings.TrimSpace(s)
}

func validateBankCard(s string) error {
	s = normalizeBankCard(s)
	if s == "" {
		return nil // 选填
	}
	if !bankCardRe.MatchString(s) {
		return fmt.Errorf("银行卡号应为 12-19 位数字")
	}
	return nil
}

func validateIDCard(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil // 选填
	}
	if !idCardRe.MatchString(s) {
		return fmt.Errorf("身份证号应为 18 位（末位可为 X）")
	}
	return nil
}

// fillWorkerPIIMasks 给工人列表/详情补掩码展示字段（不改变加密列）。
func fillWorkerPIIMasks(db *gorm.DB, ws []Worker) {
	for i := range ws {
		if ws[i].IDCardEnc != "" {
			if p, err := piiDecrypt(db, ws[i].IDCardEnc); err == nil {
				ws[i].IDCardMasked = maskIDCard(p)
				ws[i].IDCardSet = true
			}
		}
		if ws[i].BankCardEnc != "" {
			if p, err := piiDecrypt(db, ws[i].BankCardEnc); err == nil {
				ws[i].BankCardMasked = maskBankCard(p)
				ws[i].BankCardSet = true
			}
		}
	}
}
