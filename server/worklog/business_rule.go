package worklog

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"smallgo/server/database"
	"smallgo/server/response"
)

const (
	RuleTypeShiftConversion = "shift_conversion"
	RuleTypePhotoAttendance = "photo_attendance"
	RuleScopeGlobal         = "global"
	RuleScopeTeam           = "team"
	RuleScopeProject        = "project"
	RuleScopeWorker         = "worker"
)

type BusinessRule struct {
	ID                uint      `gorm:"primarykey" json:"id"`
	UserID            uint      `gorm:"not null;index:idx_business_rule_resolve,priority:1" json:"-"`
	TeamID            *uint     `gorm:"index" json:"team_id"`
	RuleType          string    `gorm:"not null;index:idx_business_rule_resolve,priority:2" json:"rule_type"`
	Name              string    `gorm:"not null" json:"name"`
	ScopeType         string    `gorm:"index;not null" json:"scope_type"`
	ScopeID           *uint     `gorm:"index" json:"scope_id"`
	ParamsJSON        string    `gorm:"not null" json:"-"`
	Priority          int       `gorm:"default:0" json:"priority"`
	EffectiveFrom     string    `json:"effective_from"`
	EffectiveTo       string    `json:"effective_to"`
	Enabled           bool      `gorm:"default:true;index:idx_business_rule_resolve,priority:3" json:"enabled"`
	Version           int       `gorm:"default:1" json:"version"`
	SourceShiftRuleID *uint     `gorm:"uniqueIndex" json:"source_shift_rule_id"`
	CreatedBy         uint      `json:"created_by"`
	UpdatedBy         uint      `json:"updated_by"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type BusinessRuleAudit struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	RuleID     uint      `gorm:"index;not null" json:"rule_id"`
	UserID     uint      `gorm:"index;not null" json:"user_id"`
	Action     string    `json:"action"`
	BeforeJSON string    `json:"before_json"`
	AfterJSON  string    `json:"after_json"`
	CreatedAt  time.Time `json:"created_at"`
}

type businessRuleInput struct {
	RuleType        string                 `json:"rule_type"`
	Name            string                 `json:"name"`
	ScopeType       string                 `json:"scope_type"`
	ScopeID         *uint                  `json:"scope_id"`
	TeamID          *uint                  `json:"team_id"`
	Params          map[string]interface{} `json:"params"`
	Priority        int                    `json:"priority"`
	EffectiveFrom   string                 `json:"effective_from"`
	EffectiveTo     string                 `json:"effective_to"`
	Enabled         *bool                  `json:"enabled"`
	ExpectedVersion *int                   `json:"expected_version"`
}

type businessRuleView struct {
	ID                uint                   `json:"id"`
	RuleType          string                 `json:"rule_type"`
	Name              string                 `json:"name"`
	ScopeType         string                 `json:"scope_type"`
	ScopeID           *uint                  `json:"scope_id"`
	TeamID            *uint                  `json:"team_id"`
	Params            map[string]interface{} `json:"params"`
	Priority          int                    `json:"priority"`
	EffectiveFrom     string                 `json:"effective_from"`
	EffectiveTo       string                 `json:"effective_to"`
	Enabled           bool                   `json:"enabled"`
	Version           int                    `json:"version"`
	SourceShiftRuleID *uint                  `json:"source_shift_rule_id"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`
}

func init() { database.RegisterModels(&BusinessRule{}, &BusinessRuleAudit{}) }

func (r BusinessRule) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.view())
}

func (r *BusinessRule) view() businessRuleView {
	var p map[string]interface{}
	_ = json.Unmarshal([]byte(r.ParamsJSON), &p)
	if p == nil {
		p = map[string]interface{}{}
	}
	return businessRuleView{ID: r.ID, RuleType: r.RuleType, Name: r.Name, ScopeType: r.ScopeType, ScopeID: r.ScopeID, TeamID: r.TeamID, Params: p, Priority: r.Priority, EffectiveFrom: r.EffectiveFrom, EffectiveTo: r.EffectiveTo, Enabled: r.Enabled, Version: r.Version, SourceShiftRuleID: r.SourceShiftRuleID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func validRuleType(s string) bool {
	return s == RuleTypeShiftConversion || s == RuleTypePhotoAttendance
}
func validRuleScope(s string) bool {
	return s == RuleScopeGlobal || s == RuleScopeTeam || s == RuleScopeProject || s == RuleScopeWorker
}

func ruleString(p map[string]interface{}, k string) string {
	switch v := p[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case json.Number:
		return v.String()
	default:
		return ""
	}
}
func ruleBool(p map[string]interface{}, k string, d bool) bool {
	v, ok := p[k].(bool)
	if !ok {
		return d
	}
	return v
}
func ruleNumber(p map[string]interface{}, k string, d float64) float64 {
	switch v := p[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	default:
		return d
	}
}

func validateBusinessRuleParams(t string, p map[string]interface{}) error {
	switch t {
	case RuleTypeShiftConversion:
		p["hours_per_day"] = ruleString(p, "hours_per_day")
		p["overtime_hours_per_day"] = ruleString(p, "overtime_hours_per_day")
		p["overtime_after_hours"] = ruleString(p, "overtime_after_hours")
		p["overtime_multiplier"] = ruleString(p, "overtime_multiplier")
		p["start_time"] = ruleString(p, "start_time")
		p["end_time"] = ruleString(p, "end_time")
		if _, err := hoursPerDayRat(ruleString(p, "hours_per_day")); err != nil {
			return fmt.Errorf("正常折算基数不正确：%s", err.Error())
		}
		if s := ruleString(p, "overtime_hours_per_day"); s != "" {
			r, ok := parsePositiveRat(s)
			if !ok || r.Cmp(maxRat(24)) > 0 {
				return fmt.Errorf("加班折算基数不正确")
			}
		}
		mode := ruleString(p, "rounding_mode")
		if mode == "" {
			p["rounding_mode"] = RoundCeil
		} else if !validRoundingMode(mode) {
			return fmt.Errorf("取整方式不正确")
		}
		if s := ruleString(p, "overtime_after_hours"); s != "" {
			r, ok := parsePositiveRat(s)
			if !ok || r.Cmp(maxRat(24)) > 0 {
				return fmt.Errorf("旧折天加班起点不正确")
			}
		}
		if s := ruleString(p, "overtime_multiplier"); s != "" {
			r, ok := parsePositiveRat(s)
			if !ok || r.Cmp(maxRat(10)) > 0 || r.Cmp(new(big.Rat).SetInt64(1)) < 0 {
				return fmt.Errorf("旧折天加班倍率不正确")
			}
		}
		st, en := ruleString(p, "start_time"), ruleString(p, "end_time")
		if (st == "") != (en == "") {
			return fmt.Errorf("起止时间需要一起填写")
		}
		if st != "" && (!validClock(st) || !validClock(en)) {
			return fmt.Errorf("起止时间格式不正确")
		}
	case RuleTypePhotoAttendance:
		slots, _ := p["slots"].([]interface{})
		if len(slots) == 0 || len(slots) > 10 {
			return fmt.Errorf("拍照考勤需要 1~10 个场次")
		}
		seenSlotIDs := map[string]bool{}
		for idx, it := range slots {
			m, ok := it.(map[string]interface{})
			if !ok || ruleString(m, "name") == "" || !validClock(ruleString(m, "start_time")) || !validClock(ruleString(m, "end_time")) {
				return fmt.Errorf("拍照考勤场次名称或时间不正确")
			}
			id := ruleString(m, "id")
			if id == "" {
				if idx == 0 {
					id = PhotoSlotMorning
				} else if idx == 1 {
					id = PhotoSlotAfternoon
				} else {
					id = fmt.Sprintf("custom_%d", idx+1)
				}
			}
			if !validPhotoSlot(id) {
				return fmt.Errorf("拍照考勤场次 ID 不正确")
			}
			if seenSlotIDs[id] {
				return fmt.Errorf("拍照考勤场次 ID 不能重复")
			}
			seenSlotIDs[id] = true
			m["id"] = id
		}
		high := ruleNumber(p, "high_confidence_distance", 0.45)
		review := ruleNumber(p, "review_distance", 0.6)
		if math.IsNaN(high) || math.IsInf(high, 0) || math.IsNaN(review) || math.IsInf(review, 0) || high < 0.3 || high > 0.8 || review < high || review > 0.9 {
			return fmt.Errorf("人脸匹配阈值不正确")
		}
		p["high_confidence_distance"] = high
		p["review_distance"] = review
		p["require_manual_review"] = ruleBool(p, "require_manual_review", true)
		p["allow_manual_fallback"] = ruleBool(p, "allow_manual_fallback", true)
	default:
		return fmt.Errorf("规则类型不正确")
	}
	return nil
}

func validatePhotoSlotIDTransition(db *gorm.DB, ruleID uint, oldJSON string, newParams map[string]interface{}) error {
	var old map[string]interface{}
	if json.Unmarshal([]byte(oldJSON), &old) != nil {
		return nil
	}
	oldSlots, _ := old["slots"].([]interface{})
	newSlots, _ := newParams["slots"].([]interface{})
	newIDs := map[string]bool{}
	for _, it := range newSlots {
		if m, ok := it.(map[string]interface{}); ok {
			if id := ruleString(m, "id"); id != "" {
				newIDs[id] = true
			}
		}
	}
	for _, it := range oldSlots {
		if m, ok := it.(map[string]interface{}); ok {
			if id := ruleString(m, "id"); id != "" && !newIDs[id] {
				var n int64
				if err := db.Model(&PhotoAttendanceSession{}).Where("rule_id = ? AND slot = ?", ruleID, id).Count(&n).Error; err != nil {
					return fmt.Errorf("%w: %v", errBusinessRuleInternal, err)
				}
				if n > 0 {
					return fmt.Errorf("已有历史记录的拍照场次 ID 不能删除或改名")
				}
			}
		}
	}
	return nil
}
func normalizeBusinessRuleInput(in *businessRuleInput) error {
	in.RuleType = strings.TrimSpace(in.RuleType)
	in.Name = strings.TrimSpace(in.Name)
	in.ScopeType = strings.TrimSpace(in.ScopeType)
	in.EffectiveFrom = strings.TrimSpace(in.EffectiveFrom)
	in.EffectiveTo = strings.TrimSpace(in.EffectiveTo)
	if !validRuleType(in.RuleType) {
		return fmt.Errorf("规则类型不正确")
	}
	if in.Name == "" || len([]rune(in.Name)) > 40 {
		return fmt.Errorf("规则名称必填且最多 40 个字")
	}
	if !validRuleScope(in.ScopeType) {
		return fmt.Errorf("规则作用域不正确")
	}
	if in.RuleType == RuleTypePhotoAttendance && in.ScopeType == RuleScopeWorker {
		return fmt.Errorf("拍照考勤规则暂不支持工人作用域")
	}
	if in.ScopeType == RuleScopeGlobal {
		in.ScopeID = nil
		in.TeamID = nil
	} else if in.ScopeType == RuleScopeTeam {
		if in.TeamID == nil || *in.TeamID == 0 {
			return fmt.Errorf("班组规则需要 team_id")
		}
		in.ScopeID = nil
	} else if in.ScopeID == nil || *in.ScopeID == 0 {
		return fmt.Errorf("工地或工人规则需要 scope_id")
	}
	if in.EffectiveFrom != "" && !validDate(in.EffectiveFrom) {
		return fmt.Errorf("生效开始日期格式不正确")
	}
	if in.EffectiveTo != "" && !validDate(in.EffectiveTo) {
		return fmt.Errorf("生效结束日期格式不正确")
	}
	if in.EffectiveFrom != "" && in.EffectiveTo != "" && in.EffectiveFrom > in.EffectiveTo {
		return fmt.Errorf("生效结束日期不能早于开始日期")
	}
	if in.Priority < -1000 || in.Priority > 1000 {
		return fmt.Errorf("优先级应在 -1000~1000 之间")
	}
	if in.Params == nil {
		in.Params = map[string]interface{}{}
	}
	return validateBusinessRuleParams(in.RuleType, in.Params)
}

func validateBusinessRuleScopeRefs(db *gorm.DB, uid uint, in *businessRuleInput) error {
	switch in.ScopeType {
	case RuleScopeTeam:
		var n int64
		if err := db.Model(&Team{}).Where("id = ? AND owner_user_id = ?", *in.TeamID, uid).Count(&n).Error; err != nil {
			return fmt.Errorf("%w: %v", errBusinessRuleInternal, err)
		}
		if n == 0 {
			return fmt.Errorf("班组不存在或不属于当前数据集")
		}
	case RuleScopeProject:
		var n int64
		if err := db.Model(&Project{}).Where("id = ? AND user_id = ?", *in.ScopeID, uid).Count(&n).Error; err != nil {
			return fmt.Errorf("%w: %v", errBusinessRuleInternal, err)
		}
		if n == 0 {
			return fmt.Errorf("工地不存在或不属于当前数据集")
		}
	case RuleScopeWorker:
		var n int64
		if err := db.Model(&Worker{}).Where("id = ? AND user_id = ?", *in.ScopeID, uid).Count(&n).Error; err != nil {
			return fmt.Errorf("%w: %v", errBusinessRuleInternal, err)
		}
		if n == 0 {
			return fmt.Errorf("工人不存在或不属于当前数据集")
		}
	}
	return nil
}

func recordBusinessRuleAudit(db *gorm.DB, ruleID, userID uint, action, before, after string) error {
	return db.Create(&BusinessRuleAudit{RuleID: ruleID, UserID: userID, Action: action, BeforeJSON: before, AfterJSON: after}).Error
}

func businessRuleAuditJSON(rule *BusinessRule) string {
	b, _ := json.Marshal(rule.view())
	return string(b)
}

func listBusinessRules(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		requestedType := strings.TrimSpace(c.Query("rule_type"))
		if !ac.canManage() && requestedType != RuleTypeShiftConversion {
			forbidden(c)
			return
		}
		q := db.Where("user_id = ?", ac.scopeUser())
		if !ac.isBoss() {
			q = q.Where("rule_type = ? AND enabled = ?", RuleTypeShiftConversion, true)
		}
		if v := strings.TrimSpace(c.Query("rule_type")); v != "" {
			q = q.Where("rule_type = ?", v)
		}
		if v := strings.TrimSpace(c.Query("scope_type")); v != "" {
			q = q.Where("scope_type = ?", v)
		}
		if v := strings.TrimSpace(c.Query("enabled")); v == "true" || v == "false" {
			q = q.Where("enabled = ?", v == "true")
		}
		var rules []BusinessRule
		if err := q.Order("rule_type ASC, priority DESC, id DESC").Find(&rules).Error; err != nil {
			response.ErrorInternal(c, "查询规则失败")
			return
		}
		views := make([]businessRuleView, 0, len(rules))
		projectID := optionalUint(c.Query("project_id"))
		workerID := optionalUint(c.Query("worker_id"))
		if ac.Role == RoleWorker {
			if ac.SelfWorkerID == nil {
				forbidden(c)
				return
			}
			workerID = ac.SelfWorkerID
		}
		date := strings.TrimSpace(c.Query("date"))
		hasContext := projectID != nil || workerID != nil || date != ""
		for i := range rules {
			v := rules[i].view()
			if (!ac.isBoss() || hasContext) && !businessRuleMatchesRecord(&rules[i], ac.TeamID, projectID, workerID, date) {
				continue
			}
			views = append(views, v)
		}
		response.Success(c, gin.H{"rules": views})
	}
}

func createBusinessRule(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		var in businessRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if err := normalizeBusinessRuleInput(&in); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		if err := validateBusinessRuleScopeRefs(db, ac.scopeUser(), &in); err != nil {
			if errors.Is(err, errBusinessRuleInternal) {
				response.ErrorInternal(c, "规则校验失败")
			} else {
				response.ErrorBadRequest(c, err.Error())
			}
			return
		}
		if in.RuleType == RuleTypeShiftConversion {
			var n int64
			if err := db.Model(&ShiftRule{}).Where("user_id = ?", ac.scopeUser()).Count(&n).Error; err != nil {
				response.ErrorInternal(c, "检查班次数量失败")
				return
			}
			if n >= maxShiftRules {
				response.ErrorBadRequest(c, "班次规则最多 20 条")
				return
			}
		}
		params, err := json.Marshal(in.Params)
		if err != nil {
			response.ErrorBadRequest(c, "规则参数格式不正确")
			return
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		rule := BusinessRule{UserID: ac.scopeUser(), TeamID: in.TeamID, RuleType: in.RuleType, Name: in.Name, ScopeType: in.ScopeType, ScopeID: in.ScopeID, ParamsJSON: string(params), Priority: in.Priority, EffectiveFrom: in.EffectiveFrom, EffectiveTo: in.EffectiveTo, Enabled: enabled, Version: 1, CreatedBy: uid, UpdatedBy: uid}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&rule).Error; err != nil {
				return err
			}
			if rule.RuleType == RuleTypeShiftConversion {
				sr, err := shiftRuleFromBusinessRule(tx, &rule, uid)
				if err != nil {
					return err
				}
				rule.SourceShiftRuleID = &sr.ID
				if err := tx.Model(&rule).Update("source_shift_rule_id", sr.ID).Error; err != nil {
					return err
				}
			}
			return recordBusinessRuleAudit(tx, rule.ID, uid, "create", "", businessRuleAuditJSON(&rule))
		}); err != nil {
			response.ErrorInternal(c, "保存规则失败")
			return
		}
		response.Success(c, gin.H{"rule": rule.view()})
	}
}

var (
	errBusinessRuleConflict = errors.New("business rule version conflict")
	errBusinessRuleInternal = errors.New("business rule storage error")
)

func updateBusinessRule(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		var rule BusinessRule
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&rule).Error; err != nil {
			notFound(c, "规则不存在")
			return
		}
		var in businessRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if err := normalizeBusinessRuleInput(&in); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		if in.RuleType != rule.RuleType {
			response.ErrorBadRequest(c, "规则类型创建后不能更改")
			return
		}
		if err := validateBusinessRuleScopeRefs(db, ac.scopeUser(), &in); err != nil {
			if errors.Is(err, errBusinessRuleInternal) {
				response.ErrorInternal(c, "规则校验失败")
			} else {
				response.ErrorBadRequest(c, err.Error())
			}
			return
		}
		if rule.RuleType == RuleTypePhotoAttendance {
			if err := validatePhotoSlotIDTransition(db, rule.ID, rule.ParamsJSON, in.Params); err != nil {
				if errors.Is(err, errBusinessRuleInternal) {
					response.ErrorInternal(c, "规则校验失败")
				} else {
					response.ErrorBadRequest(c, err.Error())
				}
				return
			}
		}
		before := businessRuleAuditJSON(&rule)
		params, err := json.Marshal(in.Params)
		if err != nil {
			response.ErrorBadRequest(c, "规则参数格式不正确")
			return
		}
		rule.Name = in.Name
		rule.ScopeType = in.ScopeType
		rule.ScopeID = in.ScopeID
		rule.TeamID = in.TeamID
		rule.ParamsJSON = string(params)
		rule.Priority = in.Priority
		rule.EffectiveFrom = in.EffectiveFrom
		rule.EffectiveTo = in.EffectiveTo
		if in.Enabled != nil {
			rule.Enabled = *in.Enabled
		}
		expectedVersion := rule.Version
		if in.ExpectedVersion != nil {
			expectedVersion = *in.ExpectedVersion
		}
		rule.Version = expectedVersion + 1
		rule.UpdatedBy = uid
		if err := db.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&BusinessRule{}).Where("id = ? AND version = ?", rule.ID, expectedVersion).Updates(map[string]interface{}{
				"name": rule.Name, "scope_type": rule.ScopeType, "scope_id": rule.ScopeID, "team_id": rule.TeamID,
				"params_json": rule.ParamsJSON, "priority": rule.Priority, "effective_from": rule.EffectiveFrom,
				"effective_to": rule.EffectiveTo, "enabled": rule.Enabled, "version": rule.Version, "updated_by": rule.UpdatedBy,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return errBusinessRuleConflict
			}
			if err := tx.First(&rule, rule.ID).Error; err != nil {
				return err
			}
			if rule.RuleType == RuleTypeShiftConversion {
				if _, err := shiftRuleFromBusinessRule(tx, &rule, uid); err != nil {
					return err
				}
			}
			return recordBusinessRuleAudit(tx, rule.ID, uid, "update", before, businessRuleAuditJSON(&rule))
		}); err != nil {
			if errors.Is(err, errBusinessRuleConflict) {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "规则已被其它页面修改，请刷新后重试")
				return
			}
			response.ErrorInternal(c, "保存规则失败")
			return
		}
		response.Success(c, gin.H{"rule": rule.view()})
	}
}

func deleteBusinessRule(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		var rule BusinessRule
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&rule).Error; err != nil {
			notFound(c, "规则不存在")
			return
		}
		before := businessRuleAuditJSON(&rule)
		rule.Enabled = false
		rule.Version++
		rule.UpdatedBy = uid
		if err := db.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&BusinessRule{}).Where("id = ? AND user_id = ? AND version = ?", rule.ID, ac.scopeUser(), rule.Version-1).Updates(map[string]interface{}{
				"enabled": false, "version": rule.Version, "updated_by": uid,
			})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return errBusinessRuleConflict
			}
			if err := tx.First(&rule, rule.ID).Error; err != nil {
				return err
			}
			if rule.RuleType == RuleTypeShiftConversion && rule.SourceShiftRuleID != nil {
				if err := tx.Model(&ShiftRule{}).Where("id = ? AND user_id = ?", *rule.SourceShiftRuleID, ac.scopeUser()).Update("enabled", false).Error; err != nil {
					return err
				}
			}
			return recordBusinessRuleAudit(tx, rule.ID, uid, "disable", before, businessRuleAuditJSON(&rule))
		}); err != nil {
			if errors.Is(err, errBusinessRuleConflict) {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "规则已被其它页面修改，请刷新后重试")
				return
			}
			response.ErrorInternal(c, "停用规则失败")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}

func listBusinessRuleAudits(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		var rule BusinessRule
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&rule).Error; err != nil {
			notFound(c, "规则不存在")
			return
		}
		var audits []BusinessRuleAudit
		if err := db.Where("rule_id = ?", rule.ID).Order("id DESC").Limit(100).Find(&audits).Error; err != nil {
			response.ErrorInternal(c, "查询审计失败")
			return
		}
		response.Success(c, gin.H{"audits": audits})
	}
}

func ruleScopeRank(s string) int {
	switch s {
	case RuleScopeWorker:
		return 4
	case RuleScopeProject:
		return 3
	case RuleScopeTeam:
		return 2
	default:
		return 1
	}
}

func resolveBusinessRule(db *gorm.DB, uid uint, teamID *uint, ruleType string, projectID, workerID *uint, date string) (*BusinessRule, error) {
	q := db.Where("user_id = ? AND rule_type = ? AND enabled = ?", uid, ruleType, true)
	if date != "" {
		q = q.Where("(effective_from = ? OR effective_from <= ?) AND (effective_to = ? OR effective_to >= ?)", "", date, "", date)
	}
	var rules []BusinessRule
	if err := q.Find(&rules).Error; err != nil {
		return nil, err
	}
	sort.SliceStable(rules, func(i, j int) bool {
		if ruleScopeRank(rules[i].ScopeType) != ruleScopeRank(rules[j].ScopeType) {
			return ruleScopeRank(rules[i].ScopeType) > ruleScopeRank(rules[j].ScopeType)
		}
		if rules[i].Priority != rules[j].Priority {
			return rules[i].Priority > rules[j].Priority
		}
		if rules[i].Version != rules[j].Version {
			return rules[i].Version > rules[j].Version
		}
		return rules[i].ID > rules[j].ID
	})
	for i := range rules {
		r := &rules[i]
		switch r.ScopeType {
		case RuleScopeGlobal:
			return r, nil
		case RuleScopeTeam:
			if teamID != nil && r.TeamID != nil && *teamID == *r.TeamID {
				return r, nil
			}
		case RuleScopeProject:
			if projectID != nil && r.ScopeID != nil && *projectID == *r.ScopeID {
				return r, nil
			}
		case RuleScopeWorker:
			if workerID != nil && r.ScopeID != nil && *workerID == *r.ScopeID {
				return r, nil
			}
		}
	}
	return nil, nil
}

func optionalUint(s string) *uint {
	s = strings.TrimSpace(s)
	if s == "" || s == "none" {
		return nil
	}
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil || v == 0 {
		return nil
	}
	u := uint(v)
	return &u
}

func resolveBusinessRuleHandler(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		ruleType := strings.TrimSpace(c.Query("rule_type"))
		if ruleType == RuleTypePhotoAttendance && !ac.canManage() {
			forbidden(c)
			return
		}
		date := strings.TrimSpace(c.Query("date"))
		if date != "" && !validDate(date) {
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
		rule, err := resolveBusinessRule(db, ac.scopeUser(), ac.TeamID, ruleType, optionalUint(c.Query("project_id")), workerID, date)
		if err != nil {
			response.ErrorInternal(c, "解析规则失败")
			return
		}
		if rule == nil {
			response.Success(c, gin.H{"rule": nil})
			return
		}
		response.Success(c, gin.H{"rule": rule.view()})
	}
}

func ruleSnapshotFields(rule *BusinessRule) (*uint, int, string) {
	if rule == nil {
		return nil, 0, ""
	}
	b, _ := json.Marshal(map[string]interface{}{"rule_id": rule.ID, "rule_type": rule.RuleType, "name": rule.Name, "version": rule.Version, "scope_type": rule.ScopeType, "scope_id": rule.ScopeID, "team_id": rule.TeamID, "priority": rule.Priority, "effective_from": rule.EffectiveFrom, "effective_to": rule.EffectiveTo, "params": rule.view().Params})
	return &rule.ID, rule.Version, string(b)
}
