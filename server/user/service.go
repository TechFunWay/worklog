package user

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"smallgo/server/auth"
	"smallgo/server/database"
	"smallgo/server/sysconfig"
	"smallgo/server/utils"

	"gorm.io/gorm"
)

// Sentinel errors — handlers map these to the documented API error codes
// (1001 / 1003 in AGENTS.md). The error message IS the user-facing text.
var (
	ErrRegisterDisabled = errors.New("注册功能已关闭")
	ErrUserExists       = errors.New("用户名已存在")
	ErrPasswordTooShort = errors.New("密码长度不能少于6位")
	ErrPasswordTooLong  = errors.New("密码长度不能超过72字节")
	ErrLastAdmin        = errors.New("不能降级、禁用或删除最后一个管理员")
	ErrUserNotFound     = errors.New("用户不存在")
	// ErrUserDeleteBlocked is returned when a registered app guard wants to
	// keep the user (its business data still references the account).
	ErrUserDeleteBlocked = errors.New("该用户在应用中已有数据，不能删除；可改为禁用账号")
	// ErrAccountDisabled 只在密码已验证通过时返回：既给本人可行动的提示，
	// 又不给猜密码的人任何账号存在性信息。
	ErrAccountDisabled  = errors.New("该账号已被禁用，请联系管理员")
	ErrFnOSNotBound     = errors.New("此飞牛 NAS 账号尚未绑定应用账号")
	ErrFnOSAlreadyBound = errors.New("此飞牛 NAS 账号已绑定其他应用账号")
	// ErrSuperAdminProtected：超级管理员是第一次注册的账号，任何账号（包括它
	// 自己）都不能通过用户管理接口改角色、禁用、删除或重置它的密码。
	ErrSuperAdminProtected = errors.New("超级管理员是第一次注册的账号，不能降级、禁用、删除或重置密码")
	// ErrAdminManageForbidden：只有超级管理员可以添加、任命、降级或管理管理员。
	ErrAdminManageForbidden = errors.New("只有超级管理员可以管理管理员账号")
)

// FnOSIdentity is the trusted identity context added by the fnOS unified
// gateway. It deliberately has no token field: gateway API tokens must never
// be persisted or passed to the browser.
type FnOSIdentity struct {
	UserID   uint
	Username string
	IsAdmin  bool
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < 6 {
		return ErrPasswordTooShort
	}
	if len(password) > 72 {
		return ErrPasswordTooLong
	}
	return nil
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// verifyStoredPassword accepts both the current plaintext-over-TLS protocol
// and the previous browser-side SHA-256 protocol. A successful legacy match is
// migrated to bcrypt(raw) by callers that can safely update the row.
func verifyStoredPassword(stored, raw, legacyMD5 string) (bool, bool) {
	if auth.VerifyPassword(stored, raw) {
		return true, auth.IsLegacyHash(stored)
	}
	for _, candidate := range []string{sha256Hex(raw), legacyMD5} {
		if candidate != "" && candidate != raw && auth.VerifyPassword(stored, candidate) {
			return true, true
		}
	}
	return false, false
}

// loginTokenTTL resolves the configured login lifetime. The login_expiry_days
// sysconfig (1-365 days, default 7) lets the admin control how often users
// must re-authenticate.
func loginTokenTTL(db *gorm.DB) time.Duration {
	days := 7
	if value, err := sysconfig.GetConfig(db, "login_expiry_days", 0); err == nil {
		if parsed, parseErr := strconv.Atoi(value); parseErr == nil && parsed >= 1 && parsed <= 365 {
			days = parsed
		}
	}
	return time.Duration(days) * 24 * time.Hour
}

func Register(db *gorm.DB, username string, password string, jwtSecret string) (map[string]interface{}, error) {
	var result map[string]interface{}
	err := db.Transaction(func(tx *gorm.DB) error {
		var userCount int64
		if err := tx.Model(&database.User{}).Count(&userCount).Error; err != nil {
			return err
		}

		if userCount > 0 {
			allowRegister, err := sysconfig.GetConfig(tx, "allow_register", 0)
			if err != nil {
				return err
			}
			if allowRegister != "true" {
				return ErrRegisterDisabled
			}
		}

		var existing database.User
		if err := tx.Where("username = ?", username).First(&existing).Error; err == nil {
			return ErrUserExists
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		if err := validatePassword(password); err != nil {
			return err
		}
		hashedPassword, err := auth.HashPassword(password)
		if err != nil {
			return err
		}

		role := "user"
		if userCount == 0 {
			role = database.RoleSuperAdmin
		}

		user := database.User{
			Username:    username,
			Password:    hashedPassword,
			Role:        role,
			Status:      1,
			APIKey:      auth.GenerateAPIKey(),
			AuthVersion: 1,
		}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}

		token, err := auth.GenerateTokenWithTTL(user.ID, user.Username, user.Role, user.AuthVersion, jwtSecret, loginTokenTTL(tx))
		if err != nil {
			return err
		}

		result = map[string]interface{}{
			"token": token,
			"user": map[string]interface{}{
				"id":       user.ID,
				"username": user.Username,
				"role":     user.Role,
			},
		}
		return nil
	})
	return result, err
}

func Login(db *gorm.DB, username string, password string, passwordMd5 string, jwtSecret string) (map[string]interface{}, error) {
	var user database.User
	if err := db.Where("username = ?", username).First(&user).Error; err != nil {
		return nil, fmt.Errorf("用户名或密码错误")
	}

	verified, needsRehash := verifyStoredPassword(user.Password, password, passwordMd5)
	if !verified {
		return nil, fmt.Errorf("用户名或密码错误")
	}

	// 密码验证通过之后才区分「被禁用」：不知道密码的攻击者拿到的仍然是通用错误，
	// 防枚举性质不变；而真实用户不再被「用户名或密码错误」误导到反复改密码。
	if user.Status != 1 {
		return nil, ErrAccountDisabled
	}
	if user.AuthVersion == 0 {
		user.AuthVersion = 1
		if err := db.Model(&user).Update("auth_version", user.AuthVersion).Error; err != nil {
			return nil, err
		}
	}
	if needsRehash {
		hashedPassword, err := auth.HashPassword(password)
		if err != nil {
			return nil, err
		}
		if err := db.Model(&user).Update("password", hashedPassword).Error; err != nil {
			return nil, err
		}
	}

	token, err := auth.GenerateTokenWithTTL(user.ID, user.Username, user.Role, user.AuthVersion, jwtSecret, loginTokenTTL(db))
	if err != nil {
		return nil, err
	}
	// 输账号密码登录同样是显式登录：解除网关隐式登录的抑制，让网关域上的
	// 后续刷新继续靠网关注入身份维持会话。
	if err := ClearFnOSSessionSuppression(db, user.ID); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"token": token,
		"user": map[string]interface{}{
			"id":       user.ID,
			"username": user.Username,
			"role":     user.Role,
		},
	}, nil
}

// LoginWithFnOS signs in the application account bound to the gateway's
// NAS-local UID. The identity must only come from the fnOS Unix-socket gateway.
func LoginWithFnOS(db *gorm.DB, identity FnOSIdentity, jwtSecret string) (map[string]interface{}, error) {
	var user database.User
	if err := db.Where("fn_os_user_id = ?", identity.UserID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrFnOSNotBound
		}
		return nil, err
	}
	if user.Status != 1 {
		return nil, fmt.Errorf("账号已停用")
	}
	if user.AuthVersion == 0 {
		user.AuthVersion = 1
		if err := db.Model(&user).Update("auth_version", user.AuthVersion).Error; err != nil {
			return nil, err
		}
	}
	if user.FnOSUsername != identity.Username {
		if err := db.Model(&user).Update("fn_os_username", identity.Username).Error; err != nil {
			return nil, err
		}
	}
	// 显式登录成功 = 用户重新要回应用登录态，解除之前的主动登出抑制。
	if err := ClearFnOSSessionSuppression(db, user.ID); err != nil {
		return nil, err
	}
	return loginResult(db, user, jwtSecret)
}

// BindFnOSAccount either creates a new application account or verifies an
// existing account, then atomically binds it to the current fnOS UID.
func BindFnOSAccount(db *gorm.DB, identity FnOSIdentity, username, password, mode, jwtSecret string) (map[string]interface{}, error) {
	if identity.UserID == 0 || identity.Username == "" {
		return nil, fmt.Errorf("飞牛登录信息无效")
	}

	var result map[string]interface{}
	err := db.Transaction(func(tx *gorm.DB) error {
		var linked database.User
		if err := tx.Where("fn_os_user_id = ?", identity.UserID).First(&linked).Error; err == nil {
			return ErrFnOSAlreadyBound
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var user database.User
		switch mode {
		case "register":
			var userCount int64
			if err := tx.Model(&database.User{}).Count(&userCount).Error; err != nil {
				return err
			}
			if userCount > 0 {
				allowRegister, err := sysconfig.GetConfig(tx, "allow_register", 0)
				if err != nil {
					return err
				}
				if allowRegister != "true" {
					return ErrRegisterDisabled
				}
			}
			if err := validatePassword(password); err != nil {
				return err
			}
			if err := tx.Where("username = ?", username).First(&user).Error; err == nil {
				return ErrUserExists
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			hashedPassword, err := auth.HashPassword(password)
			if err != nil {
				return err
			}
			role := "user"
			if userCount == 0 {
				role = database.RoleSuperAdmin
			}
			user = database.User{Username: username, Password: hashedPassword, Role: role, Status: 1, APIKey: auth.GenerateAPIKey(), AuthVersion: 1}
			if err := tx.Create(&user).Error; err != nil {
				return err
			}
		case "bind":
			if err := tx.Where("username = ?", username).First(&user).Error; err != nil || user.Status != 1 {
				return fmt.Errorf("用户名或密码错误")
			}
			verified, needsRehash := verifyStoredPassword(user.Password, password, "")
			if !verified {
				return fmt.Errorf("用户名或密码错误")
			}
			if needsRehash {
				hashedPassword, err := auth.HashPassword(password)
				if err != nil {
					return err
				}
				if err := tx.Model(&user).Update("password", hashedPassword).Error; err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("无效的绑定方式")
		}

		if user.FnOSUserID != nil && *user.FnOSUserID != identity.UserID {
			return fmt.Errorf("该应用账号已绑定其他飞牛 NAS 账号")
		}
		updates := map[string]interface{}{
			"fn_os_user_id":  identity.UserID,
			"fn_os_username": identity.Username,
		}
		if user.AuthVersion == 0 {
			user.AuthVersion = 1
			updates["auth_version"] = user.AuthVersion
		}
		if err := tx.Model(&user).Updates(updates).Error; err != nil {
			return err
		}
		user.FnOSUserID = &identity.UserID
		user.FnOSUsername = identity.Username
		// 绑定成功同样是显式登录（尤其「绑定已有账号」可能正是在解除自己之前
		// 的主动登出抑制），一并清掉，否则网关隐式登录仍被挡住。
		if err := ClearFnOSSessionSuppression(tx, user.ID); err != nil {
			return err
		}
		var err error
		result, err = loginResult(tx, user, jwtSecret)
		return err
	})
	return result, err
}

func loginResult(db *gorm.DB, user database.User, jwtSecret string) (map[string]interface{}, error) {
	token, err := auth.GenerateTokenWithTTL(user.ID, user.Username, user.Role, user.AuthVersion, jwtSecret, loginTokenTTL(db))
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"token": token,
		"user":  map[string]interface{}{"id": user.ID, "username": user.Username, "role": user.Role},
	}, nil
}

// LogoutApplicationSession 记录「用户在应用里主动退出登录」。
//
// 直连端口上这只是个审计性记录（会话就是 JWT，前端清掉即结束）；网关域上则
// 必须落一条持久化标记，否则服务端下一次请求又能从 X-Trim-Userid 把登录态
// 认回来——那种「退不掉」才是要防的。标记只抑制**隐式**登录，用户随后显式
// 点「使用飞牛 NAS 登录」或输账号密码仍然可以正常进来。
func LogoutApplicationSession(db *gorm.DB, userID uint) error {
	if userID == 0 {
		return nil
	}
	now := time.Now()
	return db.Save(&database.UserSession{
		UserID:       userID,
		Suppressed:   true,
		SuppressedAt: now,
		UpdatedAt:    now,
	}).Error
}

// ClearFnOSSessionSuppression 在用户显式登录成功后解除抑制：从这一刻起，只要
// 飞牛那侧还登录着，网关身份就可以继续隐式维持应用登录态（刷新不掉线）。
func ClearFnOSSessionSuppression(db *gorm.DB, userID uint) error {
	if userID == 0 {
		return nil
	}
	return db.Model(&database.UserSession{}).
		Where("user_id = ?", userID).
		Updates(map[string]interface{}{"suppressed": false, "updated_at": time.Now()}).Error
}

func ChangePassword(db *gorm.DB, userID uint, oldPassword string, oldPasswordMd5 string, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}

	var user database.User
	if err := db.First(&user, userID).Error; err != nil {
		return fmt.Errorf("用户不存在")
	}

	verified, _ := verifyStoredPassword(user.Password, oldPassword, oldPasswordMd5)
	if !verified {
		return fmt.Errorf("原密码不正确")
	}
	hashedPassword, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	nextVersion := user.AuthVersion + 1
	return db.Model(&user).Updates(map[string]interface{}{
		"password":     hashedPassword,
		"auth_version": nextVersion,
	}).Error
}

// UserResponse is the admin user-list payload. APIKey is intentionally
// omitted — bearer tokens must not be enumerable via the list endpoint.
// Owners read their own key via GET /api/auth/me.
type UserResponse struct {
	ID           uint   `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	Status       int    `json:"status"`
	IsSuperAdmin bool   `json:"is_super_admin"`
	CreatedAt    string `json:"created_at"`
}

func GetAllUsers(db *gorm.DB, page int, pageSize int, search string) ([]UserResponse, int64, error) {
	page, pageSize = utils.NormalizePage(page, pageSize)

	query := db.Model(&database.User{})
	if search != "" {
		query = query.Where("username LIKE ?", "%"+search+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var users []database.User
	if err := query.Order("id ASC").Offset(utils.Offset(page, pageSize)).Limit(pageSize).Find(&users).Error; err != nil {
		return nil, 0, err
	}

	userResponses := make([]UserResponse, 0, len(users))
	for _, u := range users {
		userResponses = append(userResponses, UserResponse{
			ID:           u.ID,
			Username:     u.Username,
			Role:         u.Role,
			Status:       u.Status,
			IsSuperAdmin: u.Role == database.RoleSuperAdmin,
			CreatedAt:    u.CreatedAt.Format("2006-01-02 15:04:05"),
		})
	}

	return userResponses, total, nil
}

// ensureAdminCanManage 校验调用者能不能修改目标账号：
//   - 超级管理员是第一次注册的账号，任何账号（包括它自己）都不能通过用户管理
//     接口改它的角色、状态、密码，或删除它；
//   - 普通管理员只能管理普通用户；任命/降级/禁用/删除/重置管理员账号只有
//     超级管理员能做。
func ensureAdminCanManage(actorRole string, target database.User) error {
	if target.Role == database.RoleSuperAdmin {
		return ErrSuperAdminProtected
	}
	if actorRole != database.RoleSuperAdmin && target.Role == database.RoleAdmin {
		return ErrAdminManageForbidden
	}
	return nil
}

// UpdateUser updates only the fields an admin is allowed to change (role and
// status). Sensitive columns (password, api_key, username) are intentionally
// not updatable here to avoid mass-assignment; use the dedicated endpoints.
func UpdateUser(db *gorm.DB, actorRole string, userID uint, role *string, status *int) error {
	updates := map[string]interface{}{}
	if role != nil {
		if *role != database.RoleAdmin && *role != database.RoleUser {
			return fmt.Errorf("无效的角色")
		}
		if actorRole != database.RoleSuperAdmin {
			return ErrAdminManageForbidden
		}
		updates["role"] = *role
	}
	if status != nil {
		if *status != 0 && *status != 1 {
			return fmt.Errorf("无效的状态")
		}
		updates["status"] = *status
	}
	if len(updates) == 0 {
		return fmt.Errorf("请提供要更新的角色或状态")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var target database.User
		if err := tx.First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUserNotFound
			}
			return err
		}
		if err := ensureAdminRemains(tx, target, role, status); err != nil {
			return err
		}
		if err := ensureAdminCanManage(actorRole, target); err != nil {
			return err
		}
		return tx.Model(&target).Updates(updates).Error
	})
}

func ensureAdminRemains(db *gorm.DB, target database.User, newRole *string, newStatus *int) error {
	wasActiveAdmin := database.IsAdminRole(target.Role) && target.Status == 1
	if !wasActiveAdmin {
		return nil
	}
	stillAdmin := newRole == nil || database.IsAdminRole(*newRole)
	stillActive := newStatus == nil || *newStatus == 1
	if stillAdmin && stillActive {
		return nil
	}
	var count int64
	if err := db.Model(&database.User{}).
		Where("role IN ? AND status = ?", []string{database.RoleAdmin, database.RoleSuperAdmin}, 1).
		Count(&count).Error; err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastAdmin
	}
	return nil
}

func ToggleUserStatus(db *gorm.DB, actorRole string, userID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var target database.User
		if err := tx.First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUserNotFound
			}
			return err
		}
		newStatus := 1
		if target.Status == 1 {
			newStatus = 0
		}
		if err := ensureAdminRemains(tx, target, nil, &newStatus); err != nil {
			return err
		}
		if err := ensureAdminCanManage(actorRole, target); err != nil {
			return err
		}
		return tx.Model(&target).Update("status", newStatus).Error
	})
}

func DeleteUser(db *gorm.DB, actorRole string, userID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var target database.User
		if err := tx.First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUserNotFound
			}
			return err
		}
		disabled := 0
		if err := ensureAdminRemains(tx, target, nil, &disabled); err != nil {
			return err
		}
		if err := ensureAdminCanManage(actorRole, target); err != nil {
			return err
		}
		// App guards may retain users their own business data still references.
		if blocked, err := database.UserDeletionBlocked(tx, userID); err != nil {
			return err
		} else if blocked {
			return ErrUserDeleteBlocked
		}
		if err := tx.Where("user_id = ?", userID).Delete(&database.SecurityQuestion{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&database.SystemConfig{}).Error; err != nil {
			return err
		}
		// Let apps drop their per-user metadata before the user row goes away.
		if err := database.CleanupUserAppData(tx, userID); err != nil {
			return err
		}
		return tx.Delete(&target).Error
	})
}

func ResetPassword(db *gorm.DB, actorRole string, userID uint, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	hashedPassword, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var target database.User
		if err := tx.First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUserNotFound
			}
			return err
		}
		if err := ensureAdminCanManage(actorRole, target); err != nil {
			return err
		}
		return tx.Model(&target).Updates(map[string]interface{}{
			"password":     hashedPassword,
			"auth_version": gorm.Expr("auth_version + 1"),
		}).Error
	})
}

func ResetAdminPassword(db *gorm.DB) error {
	var user database.User
	if err := db.Where("role = ?", database.RoleSuperAdmin).Order("id ASC").First(&user).Error; err != nil {
		// 还没执行超级管理员规范化（例如极早的库）时，退回最早的管理员。
		if err := db.Where("role = ?", database.RoleAdmin).Order("id ASC").First(&user).Error; err != nil {
			return fmt.Errorf("未找到管理员账号")
		}
	}

	defaultPassword := "admin123"
	hashedPassword, err := auth.HashPassword(defaultPassword)
	if err != nil {
		return err
	}
	if err := db.Model(&user).Updates(map[string]interface{}{
		"password":     hashedPassword,
		"auth_version": gorm.Expr("auth_version + 1"),
	}).Error; err != nil {
		return err
	}

	fmt.Printf("管理员密码已重置为: %s\n", defaultPassword)
	return nil
}

// EnsureSuperAdmin 兼容旧库：升级前第一次注册的账号只是 admin。若当前没有超级
// 管理员，就把最早注册的现存账号（id 最小）设为超级管理员；已有则原地不动。
// 每次启动调用都幂等，空库无操作。
func EnsureSuperAdmin(db *gorm.DB) error {
	var count int64
	if err := db.Model(&database.User{}).Where("role = ?", database.RoleSuperAdmin).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var first database.User
	if err := db.Order("id ASC").First(&first).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return db.Model(&database.User{}).Where("id = ?", first.ID).Update("role", database.RoleSuperAdmin).Error
}

// CreateUser 由超级管理员在后台直接添加账号。role 为空时按管理员创建；
// 只接受 admin / user，不能通过这个入口造出第二个超级管理员。
func CreateUser(db *gorm.DB, username, password, role string) (database.User, error) {
	var zero database.User
	name := strings.TrimSpace(username)
	if name == "" {
		return zero, fmt.Errorf("请输入用户名")
	}
	if role == "" {
		role = database.RoleAdmin
	}
	if role != database.RoleAdmin && role != database.RoleUser {
		return zero, fmt.Errorf("无效的角色")
	}
	if err := validatePassword(password); err != nil {
		return zero, err
	}
	var existing database.User
	if err := db.Where("username = ?", name).First(&existing).Error; err == nil {
		return zero, ErrUserExists
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return zero, err
	}
	hashed, err := auth.HashPassword(password)
	if err != nil {
		return zero, err
	}
	u := database.User{Username: name, Password: hashed, Role: role, Status: 1, APIKey: auth.GenerateAPIKey(), AuthVersion: 1}
	if err := db.Create(&u).Error; err != nil {
		return zero, err
	}
	return u, nil
}

func CheckAuth(db *gorm.DB, userID uint, requireLogin string) map[string]interface{} {
	result := map[string]interface{}{
		"authenticated": false,
		"require_login": requireLogin,
		"user":          nil,
	}

	if userID > 0 {
		var user database.User
		if err := db.First(&user, userID).Error; err == nil && user.Status == 1 {
			result["authenticated"] = true
			result["user"] = map[string]interface{}{
				"id":       user.ID,
				"username": user.Username,
				"role":     user.Role,
			}
		}
	}

	return result
}

func GetCurrentUser(db *gorm.DB, userID uint) (map[string]interface{}, error) {
	var user database.User
	if err := db.First(&user, userID).Error; err != nil {
		return nil, err
	}

	var sq database.SecurityQuestion
	hasQuestions := db.Where("user_id = ?", userID).First(&sq).Error == nil

	return map[string]interface{}{
		"id":                     user.ID,
		"username":               user.Username,
		"role":                   user.Role,
		"api_key":                user.APIKey,
		"has_security_questions": hasQuestions,
	}, nil
}

func RegenerateAPIKey(db *gorm.DB, userID uint) (string, error) {
	newKey := auth.GenerateAPIKey()
	if err := db.Model(&database.User{}).Where("id = ?", userID).Update("api_key", newKey).Error; err != nil {
		return "", err
	}
	return newKey, nil
}

func getJWTSecret(db *gorm.DB) string {
	var config database.SystemConfig
	if err := db.Where("user_id = ? AND key = ?", 0, "jwt_secret").First(&config).Error; err != nil {
		return ""
	}
	return config.Value
}
