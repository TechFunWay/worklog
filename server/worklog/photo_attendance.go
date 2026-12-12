package worklog

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"smallgo/server/database"
	"smallgo/server/logger"
	"smallgo/server/response"
)

// PhotoAttendanceSession 拍照考勤场次。照片与人脸描述子只在班组长手机浏览器内处理，
// 不上传服务器；这里只保存确认后的工人名单与审计信息。
type PhotoAttendanceSession struct {
	ID             uint       `gorm:"primarykey" json:"id"`
	UserID         uint       `gorm:"not null;index:idx_photo_session_scope,priority:1;uniqueIndex:idx_photo_session_user_key,priority:1" json:"-"`
	TeamID         *uint      `gorm:"index:idx_photo_session_scope,priority:3" json:"team_id"`
	ProjectID      *uint      `gorm:"index" json:"project_id"`
	Date           string     `gorm:"not null;index:idx_photo_session_scope,priority:2" json:"date"`
	Slot           string     `gorm:"not null" json:"slot"` // 稳定场次 ID，兼容 morning/afternoon/custom_N
	SlotLabel      string     `gorm:"-" json:"slot_label"`
	IdempotencyKey string     `gorm:"not null;uniqueIndex:idx_photo_session_user_key,priority:2" json:"-"`
	RequestHash    string     `gorm:"index" json:"-"`
	WorkerIDs      string     `gorm:"not null" json:"worker_ids"` // JSON 数组，仅审计
	Note           string     `json:"note"`
	Status         string     `gorm:"default:confirmed;index" json:"status"`
	RuleID         *uint      `gorm:"index" json:"rule_id"`
	RuleVersion    int        `json:"rule_version"`
	RuleSnapshot   string     `json:"rule_snapshot"`
	RevokedBy      *uint      `json:"revoked_by,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	RevokeNote     string     `json:"revoke_note,omitempty"`
	CreatedBy      uint       `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	Entries []PhotoAttendanceEntry `gorm:"foreignKey:SessionID" json:"entries,omitempty"`
}

// PhotoAttendanceEntry 拍照考勤台账。只表示出勤，不生成工资，不参与结算。
type PhotoAttendanceEntry struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	UserID    uint      `gorm:"not null;index:idx_photo_entry_scope,priority:1" json:"-"`
	TeamID    *uint     `gorm:"index:idx_photo_entry_scope,priority:3" json:"team_id"`
	SessionID uint      `gorm:"index;not null;uniqueIndex:idx_photo_entry_session_worker" json:"session_id"`
	WorkerID  uint      `gorm:"index;not null;uniqueIndex:idx_photo_entry_session_worker" json:"worker_id"`
	ProjectID *uint     `gorm:"index" json:"project_id"`
	Date      string    `gorm:"not null;index:idx_photo_entry_scope,priority:2" json:"date"`
	Slot      string    `gorm:"not null" json:"slot"`
	Status    string    `gorm:"default:confirmed;index" json:"status"` // confirmed / revoked
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	WorkerName string `gorm:"-" json:"worker_name,omitempty"`
}

const (
	PhotoAttendanceConfirmed = "confirmed"
	PhotoAttendanceRevoked   = "revoked"
	PhotoSlotMorning         = "morning"
	PhotoSlotAfternoon       = "afternoon"
	PhotoSlotCustom          = "custom"
)

func init() {
	database.RegisterModels(&PhotoAttendanceSession{}, &PhotoAttendanceEntry{})
}

type photoAttendanceConfirmInput struct {
	IdempotencyKey string `json:"idempotency_key"`
	Date           string `json:"date"`
	Slot           string `json:"slot"`
	ProjectID      *uint  `json:"project_id"`
	WorkerIDs      []uint `json:"worker_ids"`
	Note           string `json:"note"`
}

func photoRuleHasSlot(slot string, slots []interface{}) bool {
	hasStableIDs := false
	for _, it := range slots {
		if m, ok := it.(map[string]interface{}); ok {
			if id := ruleString(m, "id"); id != "" {
				hasStableIDs = true
				if id == slot {
					return true
				}
			}
		}
	}
	// 只有旧规则完全没有 id 时才按数组下标兼容。
	return !hasStableIDs && photoSlotIndex(slot) >= 0 && photoSlotIndex(slot) < len(slots)
}

func photoSlotIndex(slot string) int {
	switch slot {
	case PhotoSlotMorning:
		return 0
	case PhotoSlotAfternoon:
		return 1
	case PhotoSlotCustom:
		return 2
	default:
		if strings.HasPrefix(slot, "custom_") {
			n, _ := strconv.Atoi(strings.TrimPrefix(slot, "custom_"))
			return n - 1
		}
	}
	return -1
}

func photoRequestHash(date, slot string, projectID *uint, ids []uint) string {
	project := uint(0)
	if projectID != nil {
		project = *projectID
	}
	sorted := append([]uint(nil), ids...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	raw, _ := json.Marshal(map[string]interface{}{"date": date, "slot": slot, "project_id": project, "worker_ids": sorted})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func samePhotoRequest(session PhotoAttendanceSession, date, slot string, projectID *uint, ids []uint) bool {
	if session.Date != date || session.Slot != slot {
		return false
	}
	if (session.ProjectID == nil) != (projectID == nil) {
		return false
	}
	if session.ProjectID != nil && *session.ProjectID != *projectID {
		return false
	}
	return sameWorkerIDSet(ids, session.WorkerIDs)
}
func sameWorkerIDSet(ids []uint, raw string) bool {
	var old []uint
	if err := json.Unmarshal([]byte(raw), &old); err != nil {
		return false
	}
	if len(ids) != len(old) {
		return false
	}
	set := map[uint]bool{}
	for _, id := range old {
		set[id] = true
	}
	for _, id := range ids {
		if !set[id] {
			return false
		}
	}
	return true
}

var stablePhotoSlotPattern = regexp.MustCompile(`^slot_[a-z0-9_-]{1,40}$`)

func validPhotoSlot(s string) bool {
	if s == PhotoSlotMorning || s == PhotoSlotAfternoon || s == PhotoSlotCustom || stablePhotoSlotPattern.MatchString(s) {
		return true
	}
	if !strings.HasPrefix(s, "custom_") {
		return false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(s, "custom_"))
	return err == nil && n >= 3 && n <= 99
}

func photoMark(ok bool) string {
	if ok {
		return "是"
	}
	return ""
}

func appendUniqueString(items []string, value string) []string {
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}

func photoProjectScope(q *gorm.DB, projectID *uint) *gorm.DB {
	if projectID == nil {
		return q.Where("project_id IS NULL")
	}
	return q.Where("project_id = ?", *projectID)
}

// loadPhotoAttendanceEntries 读取已确认的拍照考勤台账，供月度/时间段/网格合并展示。
func photoTeamFilter(ac *access) *uint {
	if ac == nil || ac.isBoss() {
		return nil
	}
	return ac.TeamID
}

func loadPhotoAttendanceEntries(db *gorm.DB, uid uint, start, end string, pf projectFilter, teamID *uint, workerID uint) ([]PhotoAttendanceEntry, error) {
	q := db.Where("user_id = ? AND status = ? AND date BETWEEN ? AND ?", uid, PhotoAttendanceConfirmed, start, end)
	if teamID != nil {
		q = q.Where("team_id = ?", *teamID)
	}
	q = pf.apply(q)
	if workerID > 0 {
		q = q.Where("worker_id = ?", workerID)
	}
	var entries []PhotoAttendanceEntry
	if err := q.Order("date ASC, id ASC").Find(&entries).Error; err != nil {
		return nil, err
	}
	return entries, nil
}

func fillPhotoAttendanceWorkerNames(db *gorm.DB, entries []PhotoAttendanceEntry) {
	if len(entries) == 0 {
		return
	}
	ids := make([]uint, 0, len(entries))
	seen := map[uint]bool{}
	for _, e := range entries {
		if !seen[e.WorkerID] {
			seen[e.WorkerID] = true
			ids = append(ids, e.WorkerID)
		}
	}
	var workers []Worker
	db.Where("id IN ?", ids).Find(&workers)
	names := make(map[uint]string, len(workers))
	for _, w := range workers {
		names[w.ID] = w.Name
	}
	for i := range entries {
		entries[i].WorkerName = names[entries[i].WorkerID]
	}
}

func listPhotoAttendanceSessions(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		if !ac.canManage() {
			forbidden(c)
			return
		}
		date := strings.TrimSpace(c.Query("date"))
		if !validDate(date) {
			response.ErrorBadRequest(c, "日期格式应为 YYYY-MM-DD")
			return
		}
		pf, ok := parseProjectFilter(c)
		if !ok {
			response.ErrorBadRequest(c, "project_id 参数不正确")
			return
		}
		q := db.Where("user_id = ? AND date = ?", ac.scopeUser(), date)
		if !ac.isBoss() && ac.TeamID != nil {
			q = q.Where("team_id = ?", *ac.TeamID)
		}
		q = pf.apply(q)
		var sessions []PhotoAttendanceSession
		if err := q.Preload("Entries").Order("id DESC").Limit(50).Find(&sessions).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		for i := range sessions {
			sessions[i].SlotLabel = photoSessionSlotLabel(sessions[i])
		}
		response.Success(c, gin.H{"sessions": sessions})
	}
}

func confirmPhotoAttendance(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.canManage() {
			forbidden(c)
			return
		}
		var in photoAttendanceConfirmInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
		in.Date = strings.TrimSpace(in.Date)
		in.Slot = strings.TrimSpace(in.Slot)
		in.Note = strings.TrimSpace(in.Note)
		if len(in.IdempotencyKey) < 8 || len(in.IdempotencyKey) > 64 {
			response.ErrorBadRequest(c, "幂等键长度应为 8~64 个字符")
			return
		}
		if !validDate(in.Date) {
			response.ErrorBadRequest(c, "日期格式应为 YYYY-MM-DD")
			return
		}
		if !validPhotoSlot(in.Slot) {
			response.ErrorBadRequest(c, "考勤场次不正确")
			return
		}
		if len(in.Note) > 120 {
			response.ErrorBadRequest(c, "备注最多 120 个字")
			return
		}
		if len(in.WorkerIDs) == 0 || len(in.WorkerIDs) > 500 {
			response.ErrorBadRequest(c, "请选择 1~500 名工人")
			return
		}
		seen := map[uint]bool{}
		ids := make([]uint, 0, len(in.WorkerIDs))
		for _, id := range in.WorkerIDs {
			if id == 0 || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			response.ErrorBadRequest(c, "工人名单不正确")
			return
		}
		if in.ProjectID != nil && *in.ProjectID > 0 {
			var project Project
			if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), *in.ProjectID).First(&project).Error; err != nil {
				response.ErrorBadRequest(c, "工地不存在")
				return
			}
		} else {
			in.ProjectID = nil
		}

		requestHash := photoRequestHash(in.Date, in.Slot, in.ProjectID, ids)
		// 同一幂等键重试直接返回首次结果；payload 不一致必须拒绝。
		var existing PhotoAttendanceSession
		idempotencyQ := db.Where("user_id = ? AND idempotency_key = ?", ac.scopeUser(), in.IdempotencyKey)
		if !ac.isBoss() && ac.TeamID != nil {
			idempotencyQ = idempotencyQ.Where("team_id = ?", *ac.TeamID)
		}
		if err := idempotencyQ.Preload("Entries").First(&existing).Error; err == nil {
			if (existing.RequestHash != "" && existing.RequestHash != requestHash) || (existing.RequestHash == "" && !samePhotoRequest(existing, in.Date, in.Slot, in.ProjectID, ids)) {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该幂等键已用于其它拍照考勤请求，请重新提交")
				return
			}
			response.Success(c, gin.H{"session": existing, "duplicate": true})
			return
		}
		// 同一天同一场次同一工地只允许确认一次，避免换键重复提交。
		q := db.Where("user_id = ? AND date = ? AND slot = ? AND status = ?", ac.scopeUser(), in.Date, in.Slot, PhotoAttendanceConfirmed)
		if ac.TeamID != nil {
			q = q.Where("team_id = ?", *ac.TeamID)
		}
		q = photoProjectScope(q, in.ProjectID)
		if err := q.Preload("Entries").First(&existing).Error; err == nil {
			if sameWorkerIDSet(ids, existing.WorkerIDs) {
				response.Success(c, gin.H{"session": existing, "duplicate": true})
				return
			}
			response.Error(c, http.StatusConflict, response.CodeBadRequest, "该场次已确认且工人名单不同，请撤回后重新确认")
			return
		}

		var workers []Worker
		if err := db.Where("user_id = ? AND id IN ? AND status = ?", ac.scopeUser(), ids, "active").Find(&workers).Error; err != nil {
			response.ErrorInternal(c, "校验工人失败")
			return
		}
		if len(workers) != len(ids) {
			response.ErrorBadRequest(c, "部分工人不存在或已归档，请刷新后重试")
			return
		}
		// 组长只能给当前班组已绑定花名册的工人打卡；空花名册必须失败关闭。
		if !ac.isBoss() && ac.TeamID != nil {
			var memberWorkerIDs []uint
			if err := db.Model(&TeamMember{}).Where("team_id = ? AND status = ? AND worker_id IS NOT NULL", *ac.TeamID, "active").Pluck("worker_id", &memberWorkerIDs).Error; err != nil {
				response.ErrorInternal(c, "校验班组花名册失败")
				return
			}
			if len(memberWorkerIDs) == 0 {
				response.ErrorBadRequest(c, "当前班组未绑定工人花名册，不能确认拍照考勤")
				return
			}
			allowed := map[uint]bool{}
			for _, id := range memberWorkerIDs {
				allowed[id] = true
			}
			for _, id := range ids {
				if !allowed[id] {
					response.ErrorBadRequest(c, "所选工人不在当前班组，请刷新名单")
					return
				}
			}
		}

		photoRule, err := resolveBusinessRule(db, ac.scopeUser(), ac.TeamID, RuleTypePhotoAttendance, in.ProjectID, nil, in.Date)
		if err != nil {
			response.ErrorInternal(c, "解析拍照考勤规则失败")
			return
		}
		if photoRule == nil && in.Slot != PhotoSlotMorning && in.Slot != PhotoSlotAfternoon {
			response.ErrorBadRequest(c, "未配置拍照考勤规则时仅支持早场和午场")
			return
		}
		if photoRule != nil {
			var params map[string]interface{}
			_ = json.Unmarshal([]byte(photoRule.ParamsJSON), &params)
			slots, _ := params["slots"].([]interface{})
			if !photoRuleHasSlot(in.Slot, slots) {
				response.ErrorBadRequest(c, "该打卡场次不在当前拍照考勤规则中")
				return
			}
		}
		workerJSON, _ := json.Marshal(ids)
		session := PhotoAttendanceSession{
			UserID: ac.scopeUser(), TeamID: ac.TeamID, ProjectID: in.ProjectID, Date: in.Date, Slot: in.Slot,
			IdempotencyKey: in.IdempotencyKey, RequestHash: requestHash, WorkerIDs: string(workerJSON), Note: in.Note,
			Status: PhotoAttendanceConfirmed, CreatedBy: uid,
		}
		session.RuleID, session.RuleVersion, session.RuleSnapshot = ruleSnapshotFields(photoRule)
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&session).Error; err != nil {
				return err
			}
			entries := make([]PhotoAttendanceEntry, 0, len(ids))
			for _, id := range ids {
				entries = append(entries, PhotoAttendanceEntry{
					UserID: ac.scopeUser(), TeamID: ac.TeamID, SessionID: session.ID, WorkerID: id,
					ProjectID: in.ProjectID, Date: in.Date, Slot: in.Slot, Status: PhotoAttendanceConfirmed,
				})
			}
			if err := tx.CreateInBatches(&entries, 100).Error; err != nil {
				return err
			}
			session.Entries = entries
			return nil
		})
		if err != nil {
			var confirmed PhotoAttendanceSession
			q := db.Where("user_id = ? AND date = ? AND slot = ? AND status = ?", ac.scopeUser(), in.Date, in.Slot, PhotoAttendanceConfirmed)
			if ac.TeamID != nil {
				q = q.Where("team_id = ?", *ac.TeamID)
			}
			q = photoProjectScope(q, in.ProjectID)
			if findErr := q.Preload("Entries").First(&confirmed).Error; findErr == nil {
				if !sameWorkerIDSet(ids, confirmed.WorkerIDs) {
					response.Error(c, http.StatusConflict, response.CodeBadRequest, "该场次已确认且工人名单不同，请撤回后重新确认")
					return
				}
				fillPhotoAttendanceWorkerNames(db, confirmed.Entries)
				response.Success(c, gin.H{"session": confirmed, "duplicate": true})
				return
			}
			var keyConflict PhotoAttendanceSession
			if findErr := db.Where("user_id = ? AND idempotency_key = ?", ac.scopeUser(), in.IdempotencyKey).Preload("Entries").First(&keyConflict).Error; findErr == nil {
				if (keyConflict.RequestHash != "" && keyConflict.RequestHash == requestHash) || (keyConflict.RequestHash == "" && samePhotoRequest(keyConflict, in.Date, in.Slot, in.ProjectID, ids)) {
					response.Success(c, gin.H{"session": keyConflict, "duplicate": true})
					return
				}
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该幂等键已用于其它拍照考勤请求，请重新提交")
				return
			}
			logger.Error("拍照考勤保存失败 user=%d team=%v err=%v", uid, ac.TeamID, err)
			response.ErrorInternal(c, "保存失败")
			return
		}
		fillPhotoAttendanceWorkerNames(db, session.Entries)
		session.SlotLabel = photoSessionSlotLabel(session)
		response.Success(c, gin.H{"session": session, "duplicate": false})
	}
}

func revokePhotoAttendanceSession(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.canManage() {
			forbidden(c)
			return
		}
		var session PhotoAttendanceSession
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&session).Error; err != nil {
			notFound(c, "考勤场次不存在")
			return
		}
		if !ac.isBoss() && ac.TeamID != nil && (session.TeamID == nil || *session.TeamID != *ac.TeamID) {
			forbidden(c)
			return
		}
		if session.Status == PhotoAttendanceRevoked {
			response.Success(c, gin.H{"ok": true})
			return
		}
		now := time.Now()
		revokeNote := strings.TrimSpace(c.Query("note"))
		if len([]rune(revokeNote)) > 120 {
			response.ErrorBadRequest(c, "撤回备注最多 120 个字")
			return
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&session).Updates(map[string]interface{}{"status": PhotoAttendanceRevoked, "revoked_by": uid, "revoked_at": now, "revoke_note": revokeNote}).Error; err != nil {
				return err
			}
			return tx.Model(&PhotoAttendanceEntry{}).Where("session_id = ?", session.ID).Update("status", PhotoAttendanceRevoked).Error
		})
		if err != nil {
			response.ErrorInternal(c, "撤回失败")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}

// photoAttendanceSlotsLabel 用于考勤表展示，不参与任何金额计算。
func photoSessionSlotLabel(session PhotoAttendanceSession) string {
	var snap map[string]interface{}
	if json.Unmarshal([]byte(session.RuleSnapshot), &snap) == nil {
		if params, ok := snap["params"].(map[string]interface{}); ok {
			if slots, ok := params["slots"].([]interface{}); ok {
				hasStableIDs := false
				for _, it := range slots {
					if m, ok := it.(map[string]interface{}); ok {
						if id := ruleString(m, "id"); id != "" {
							hasStableIDs = true
							if id == session.Slot {
								return ruleString(m, "name")
							}
						}
					}
				}
				if !hasStableIDs {
					if idx := photoSlotIndex(session.Slot); idx >= 0 && idx < len(slots) {
						if m, ok := slots[idx].(map[string]interface{}); ok {
							return ruleString(m, "name")
						}
					}
				}
			}
		}
	}
	switch session.Slot {
	case PhotoSlotMorning:
		return "早场"
	case PhotoSlotAfternoon:
		return "午场"
	default:
		return "其他场次"
	}
}

func photoAttendanceSlotsLabel(slots []string) string {
	if len(slots) == 0 {
		return ""
	}
	labels := make([]string, 0, len(slots))
	for _, s := range slots {
		switch s {
		case PhotoSlotMorning:
			labels = append(labels, "早")
		case PhotoSlotAfternoon:
			labels = append(labels, "午")
		default:
			labels = append(labels, "自定义")
		}
	}
	return fmt.Sprintf("拍照考勤(%s)", strings.Join(labels, "+"))
}
