package worklog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"smallgo/server/database"
	"smallgo/server/logger"
	"smallgo/server/response"
)

const (
	AttendanceAppealPending  = "pending"
	AttendanceAppealApproved = "approved"
	AttendanceAppealRejected = "rejected"
)

type AttendanceAppeal struct {
	ID                uint       `gorm:"primarykey" json:"id"`
	UserID            uint       `gorm:"index;not null" json:"-"`
	TeamID            *uint      `gorm:"index" json:"team_id"`
	WorkerID          uint       `gorm:"index;not null" json:"worker_id"`
	ProjectID         *uint      `gorm:"index" json:"project_id"`
	Date              string     `gorm:"index;not null" json:"date"`
	Slot              string     `json:"slot"`
	SlotLabelSnapshot string     `json:"-"`
	SessionID         *uint      `gorm:"index" json:"session_id"`
	Category          string     `json:"category"`
	Content           string     `json:"content"`
	Status            string     `gorm:"default:pending;index" json:"status"`
	CreatedBy         uint       `json:"created_by"`
	ReviewedBy        *uint      `json:"reviewed_by"`
	ReviewedAt        *time.Time `json:"reviewed_at"`
	ReviewNote        string     `json:"review_note"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

	SlotLabel    string `gorm:"-" json:"slot_label,omitempty"`
	WorkerName   string `gorm:"-" json:"worker_name,omitempty"`
	ProjectName  string `gorm:"-" json:"project_name,omitempty"`
	ReviewerName string `gorm:"-" json:"reviewer_name,omitempty"`
}

type attendanceAppealInput struct {
	WorkerID  uint   `json:"worker_id"`
	ProjectID *uint  `json:"project_id"`
	Date      string `json:"date"`
	Slot      string `json:"slot"`
	SessionID *uint  `json:"session_id"`
	Category  string `json:"category"`
	Content   string `json:"content"`
}

func init() { database.RegisterModels(&AttendanceAppeal{}) }

func createAttendanceAppeal(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		var in attendanceAppealInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if ac.Role == RoleWorker {
			if ac.SelfWorkerID == nil {
				forbidden(c)
				return
			}
			in.WorkerID = *ac.SelfWorkerID
		}
		if in.WorkerID == 0 {
			response.ErrorBadRequest(c, "请选择工人")
			return
		}
		in.Date = strings.TrimSpace(in.Date)
		in.Slot = strings.TrimSpace(in.Slot)
		in.Category = strings.TrimSpace(in.Category)
		in.Content = strings.TrimSpace(in.Content)
		if !validDate(in.Date) {
			response.ErrorBadRequest(c, "日期格式应为 YYYY-MM-DD")
			return
		}
		if in.Slot != "" && !validPhotoSlot(in.Slot) {
			response.ErrorBadRequest(c, "考勤场次不正确")
			return
		}
		if in.Category == "" || len([]rune(in.Category)) > 30 {
			response.ErrorBadRequest(c, "请填写 1~30 字的申诉类型")
			return
		}
		if len([]rune(in.Content)) < 5 || len([]rune(in.Content)) > 500 {
			response.ErrorBadRequest(c, "申诉说明需为 5~500 个字")
			return
		}
		var worker Worker
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), in.WorkerID).First(&worker).Error; err != nil {
			response.ErrorBadRequest(c, "工人不存在")
			return
		}
		if !ac.isBoss() && ac.TeamID != nil {
			var n int64
			if err := db.Model(&TeamMember{}).Where("team_id = ? AND worker_id = ? AND status = ?", *ac.TeamID, in.WorkerID, "active").Count(&n).Error; err != nil {
				response.ErrorInternal(c, "校验班组工人失败")
				return
			}
			if n == 0 {
				forbidden(c)
				return
			}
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
		if in.SessionID != nil {
			var session PhotoAttendanceSession
			if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), *in.SessionID).First(&session).Error; err != nil {
				response.ErrorBadRequest(c, "拍照场次不存在")
				return
			}
			if !ac.isBoss() && ac.TeamID != nil && (session.TeamID == nil || *session.TeamID != *ac.TeamID) {
				forbidden(c)
				return
			}
			if session.Date != in.Date {
				response.ErrorBadRequest(c, "申诉日期与拍照场次不一致")
				return
			}
			if in.Slot != "" && session.Slot != in.Slot {
				response.ErrorBadRequest(c, "申诉场次与拍照场次不一致")
				return
			}
			if in.ProjectID != nil && (session.ProjectID == nil || *session.ProjectID != *in.ProjectID) {
				response.ErrorBadRequest(c, "申诉工地与拍照场次不一致")
				return
			}
			var n int64
			db.Model(&PhotoAttendanceEntry{}).Where("session_id = ? AND worker_id = ?", session.ID, in.WorkerID).Count(&n)
			if n == 0 {
				response.ErrorBadRequest(c, "该工人不在此拍照场次中")
				return
			}
		}
		appealTeamID := ac.TeamID
		if ac.isBoss() {
			appealTeamID = nil
			var member TeamMember
			if err := db.Where("worker_id = ? AND status = ?", in.WorkerID, "active").Order("id ASC").First(&member).Error; err == nil {
				appealTeamID = &member.TeamID
			}
		}
		appeal := AttendanceAppeal{UserID: ac.scopeUser(), TeamID: appealTeamID, WorkerID: in.WorkerID, ProjectID: in.ProjectID, Date: in.Date, Slot: in.Slot, SessionID: in.SessionID, Category: in.Category, Content: in.Content, Status: AttendanceAppealPending, CreatedBy: uid}
		appeal.SlotLabelSnapshot = attendanceAppealSlotLabel(db, appeal)
		if err := db.Create(&appeal).Error; err != nil {
			logger.Error("提交考勤申诉失败 user=%d worker=%d err=%v", uid, appeal.WorkerID, err)
			response.ErrorInternal(c, "提交申诉失败")
			return
		}
		appeal.WorkerName = worker.Name
		response.Success(c, gin.H{"appeal": appeal})
	}
}

func attendanceAppealSlots(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		date := strings.TrimSpace(c.Query("date"))
		if !validDate(date) {
			response.ErrorBadRequest(c, "日期格式应为 YYYY-MM-DD")
			return
		}
		workerID := optionalUint(c.Query("worker_id"))
		if ac.Role == RoleWorker {
			if ac.SelfWorkerID == nil {
				forbidden(c)
				return
			}
			workerID = ac.SelfWorkerID
		}
		teamID := ac.TeamID
		if ac.isBoss() {
			teamID = nil
			if workerID != nil {
				var member TeamMember
				if err := db.Where("worker_id = ? AND status = ?", *workerID, "active").Order("id ASC").First(&member).Error; err == nil {
					teamID = &member.TeamID
				}
			}
		}
		rule, err := resolveBusinessRule(db, ac.scopeUser(), teamID, RuleTypePhotoAttendance, optionalUint(c.Query("project_id")), workerID, date)
		if err != nil {
			response.ErrorInternal(c, "查询打卡场次失败")
			return
		}
		slots := make([]map[string]string, 0)
		if rule != nil {
			var params map[string]interface{}
			_ = json.Unmarshal([]byte(rule.ParamsJSON), &params)
			if raw, ok := params["slots"].([]interface{}); ok {
				for _, it := range raw {
					if m, ok := it.(map[string]interface{}); ok {
						slots = append(slots, map[string]string{"id": ruleString(m, "id"), "name": ruleString(m, "name"), "start_time": ruleString(m, "start_time"), "end_time": ruleString(m, "end_time")})
					}
				}
			}
		}
		response.Success(c, gin.H{"slots": slots})
	}
}

func attendanceAppealSlotLabel(db *gorm.DB, appeal AttendanceAppeal) string {
	if appeal.SessionID != nil {
		var session PhotoAttendanceSession
		if err := db.Where("id = ?", *appeal.SessionID).First(&session).Error; err == nil {
			return photoSessionSlotLabel(session)
		}
	}
	rule, err := resolveBusinessRule(db, appeal.UserID, appeal.TeamID, RuleTypePhotoAttendance, appeal.ProjectID, &appeal.WorkerID, appeal.Date)
	if err == nil && rule != nil {
		var params map[string]interface{}
		if json.Unmarshal([]byte(rule.ParamsJSON), &params) == nil {
			if slots, ok := params["slots"].([]interface{}); ok {
				for _, it := range slots {
					if m, ok := it.(map[string]interface{}); ok && ruleString(m, "id") == appeal.Slot {
						return ruleString(m, "name")
					}
				}
			}
		}
	}
	switch appeal.Slot {
	case PhotoSlotMorning:
		return "早场"
	case PhotoSlotAfternoon:
		return "午场"
	default:
		return appeal.Slot
	}
}
func listAttendanceAppeals(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		q := db.Where("user_id = ?", ac.scopeUser())
		if ac.Role == RoleWorker {
			if ac.SelfWorkerID == nil {
				forbidden(c)
				return
			}
			q = q.Where("worker_id = ?", *ac.SelfWorkerID)
		} else if !ac.isBoss() && ac.TeamID != nil {
			q = q.Where("team_id = ?", *ac.TeamID)
		}
		if status := strings.TrimSpace(c.Query("status")); status != "" {
			q = q.Where("status = ?", status)
		}
		if date := strings.TrimSpace(c.Query("date")); date != "" {
			q = q.Where("date = ?", date)
		}
		var items []AttendanceAppeal
		if err := q.Order("id DESC").Limit(200).Find(&items).Error; err != nil {
			response.ErrorInternal(c, "查询申诉失败")
			return
		}
		workerIDs := make([]uint, 0, len(items))
		projectIDs := make([]uint, 0)
		reviewerIDs := make([]uint, 0)
		for i := range items {
			workerIDs = append(workerIDs, items[i].WorkerID)
			if items[i].ProjectID != nil {
				projectIDs = append(projectIDs, *items[i].ProjectID)
			}
			if items[i].ReviewedBy != nil {
				reviewerIDs = append(reviewerIDs, *items[i].ReviewedBy)
			}
		}
		workerNames := map[uint]string{}
		projectNames := map[uint]string{}
		userNames := map[uint]string{}
		if len(workerIDs) > 0 {
			var ws []Worker
			if err := db.Select("id", "name").Where("id IN ?", workerIDs).Find(&ws).Error; err != nil {
				response.ErrorInternal(c, "查询申诉失败")
				return
			}
			for _, w := range ws {
				workerNames[w.ID] = w.Name
			}
		}
		if len(projectIDs) > 0 {
			var ps []Project
			if err := db.Select("id", "name").Where("id IN ?", projectIDs).Find(&ps).Error; err != nil {
				response.ErrorInternal(c, "查询申诉失败")
				return
			}
			for _, p := range ps {
				projectNames[p.ID] = p.Name
			}
		}
		if len(reviewerIDs) > 0 {
			var us []database.User
			if err := db.Select("id", "username").Where("id IN ?", reviewerIDs).Find(&us).Error; err != nil {
				response.ErrorInternal(c, "查询申诉失败")
				return
			}
			for _, u := range us {
				userNames[u.ID] = u.Username
			}
		}
		sessionLabels := map[uint]string{}
		sessionIDs := make([]uint, 0)
		for i := range items {
			if items[i].SessionID != nil {
				sessionIDs = append(sessionIDs, *items[i].SessionID)
			}
		}
		if len(sessionIDs) > 0 {
			var sessions []PhotoAttendanceSession
			if err := db.Where("id IN ?", sessionIDs).Find(&sessions).Error; err != nil {
				response.ErrorInternal(c, "查询申诉失败")
				return
			}
			for _, s := range sessions {
				sessionLabels[s.ID] = photoSessionSlotLabel(s)
			}
		}
		labelCache := map[string]string{}
		for i := range items {
			if items[i].SlotLabelSnapshot != "" {
				items[i].SlotLabel = items[i].SlotLabelSnapshot
			} else if items[i].SessionID != nil {
				items[i].SlotLabel = sessionLabels[*items[i].SessionID]
			} else {
				teamID := uint(0)
				if items[i].TeamID != nil {
					teamID = *items[i].TeamID
				}
				projectID := uint(0)
				if items[i].ProjectID != nil {
					projectID = *items[i].ProjectID
				}
				key := fmt.Sprintf("%d:%d:%d:%s:%s", teamID, projectID, items[i].WorkerID, items[i].Date, items[i].Slot)
				if label, ok := labelCache[key]; ok {
					items[i].SlotLabel = label
				} else {
					items[i].SlotLabel = attendanceAppealSlotLabel(db, items[i])
					labelCache[key] = items[i].SlotLabel
				}
			}
			items[i].WorkerName = workerNames[items[i].WorkerID]
			if items[i].ProjectID != nil {
				items[i].ProjectName = projectNames[*items[i].ProjectID]
			}
			if items[i].ReviewedBy != nil {
				items[i].ReviewerName = userNames[*items[i].ReviewedBy]
			}
		}
		response.Success(c, gin.H{"appeals": items})
	}
}

func reviewAttendanceAppeal(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.canManage() {
			forbidden(c)
			return
		}
		var appeal AttendanceAppeal
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&appeal).Error; err != nil {
			notFound(c, "申诉不存在")
			return
		}
		if !ac.isBoss() && ac.TeamID != nil {
			if appeal.TeamID == nil || *appeal.TeamID != *ac.TeamID {
				forbidden(c)
				return
			}
			var n int64
			if err := db.Model(&TeamMember{}).Where("team_id = ? AND worker_id = ? AND status = ?", *ac.TeamID, appeal.WorkerID, "active").Count(&n).Error; err != nil {
				response.ErrorInternal(c, "校验班组工人失败")
				return
			}
			if n == 0 {
				forbidden(c)
				return
			}
		}
		var in struct {
			Action string `json:"action"`
			Note   string `json:"note"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		in.Action = strings.TrimSpace(in.Action)
		in.Note = strings.TrimSpace(in.Note)
		if in.Action != "approve" && in.Action != "reject" {
			response.ErrorBadRequest(c, "审核动作不正确")
			return
		}
		if len([]rune(in.Note)) > 300 {
			response.ErrorBadRequest(c, "审核备注最多 300 个字")
			return
		}
		if appeal.Status != AttendanceAppealPending {
			response.ErrorBadRequest(c, "该申诉已处理")
			return
		}
		now := time.Now()
		appeal.ReviewedBy = &uid
		appeal.ReviewedAt = &now
		appeal.ReviewNote = in.Note
		if in.Action == "approve" {
			appeal.Status = AttendanceAppealApproved
		} else {
			appeal.Status = AttendanceAppealRejected
		}
		res := db.Model(&AttendanceAppeal{}).Where("id = ? AND user_id = ? AND status = ?", appeal.ID, ac.scopeUser(), AttendanceAppealPending).Updates(map[string]interface{}{
			"status": appeal.Status, "reviewed_by": uid, "reviewed_at": now, "review_note": appeal.ReviewNote,
		})
		if res.Error != nil {
			logger.Error("审核考勤申诉失败 user=%d appeal=%d err=%v", uid, appeal.ID, res.Error)
			response.ErrorInternal(c, "审核失败")
			return
		}
		if res.RowsAffected == 0 {
			response.Error(c, http.StatusConflict, response.CodeBadRequest, "该申诉已被其它请求处理，请刷新后重试")
			return
		}
		response.Success(c, gin.H{"appeal": appeal})
	}
}
