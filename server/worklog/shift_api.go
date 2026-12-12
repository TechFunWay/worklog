// shift_api.go — 班次规则的增删改查（老板维护，全局共享）。
package worklog

import (
	"math/big"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"smallgo/server/response"
)

// maxShiftRules 班次规则上限：常见就白班/夜班/中班几条，给 20 条足够。
const maxShiftRules = 20

func listShiftRules(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		var rules []ShiftRule
		if err := db.Where("user_id = ?", uid).
			Order("sort_order ASC, id ASC").Find(&rules).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		visible := make([]ShiftRule, 0, len(rules))
		for i := range rules {
			var br BusinessRule
			err := db.Where("user_id = ? AND source_shift_rule_id = ?", uid, rules[i].ID).First(&br).Error
			if err == nil && br.ScopeType != RuleScopeGlobal {
				continue
			}
			visible = append(visible, rules[i])
		}
		response.Success(c, gin.H{"rules": visible})
	}
}

type shiftRuleInput struct {
	Name                string  `json:"name"`
	HoursPerDay         string  `json:"hours_per_day"`
	StartTime           *string `json:"start_time"`
	EndTime             *string `json:"end_time"`
	OvertimeAfterHours  *string `json:"overtime_after_hours"`
	OvertimeMultiplier  *string `json:"overtime_multiplier"`
	OvertimeHoursPerDay *string `json:"overtime_hours_per_day"`
	RoundingMode        *string `json:"rounding_mode"`
	Enabled             *bool   `json:"enabled"`
	SortOrder           int     `json:"sort_order"`
}

func shiftInputString(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

// normalizeShiftInput 校验并规整入参（新增与修改共用）。
func normalizeShiftInput(in *shiftRuleInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return errStr("请填写班次名称")
	}
	if len([]rune(in.Name)) > 20 {
		return errStr("班次名称最多 20 个字")
	}
	if _, err := hoursPerDayRat(in.HoursPerDay); err != nil {
		return err
	}
	// 起止时间要么都填要么都不填：只填一半无法算工时。
	start, end := shiftInputString(in.StartTime), shiftInputString(in.EndTime)
	if (in.StartTime == nil) != (in.EndTime == nil) {
		return errStr("起止时间要一起填，或都留空手填工时")
	}
	if start != "" || end != "" {
		if !validClock(start) || !validClock(end) {
			return errStr("起止时间格式应为 HH:MM")
		}
	}
	// 加班阈值：留空=不启用；填了必须 > 0 且不超过 24。
	if v := shiftInputString(in.OvertimeAfterHours); v != "" {
		r, ok := parsePositiveRat(v)
		if !ok {
			return errStr("加班起点必须是大于 0 的数字")
		}
		if r.Cmp(maxRat(24)) > 0 {
			return errStr("加班起点不能超过 24 小时")
		}
	}
	// 工时统计：加班基数可独立设置，留空沿用正常基数。
	if v := shiftInputString(in.OvertimeHoursPerDay); v != "" {
		r, ok := parsePositiveRat(v)
		if !ok {
			return errStr("加班折算基数必须是大于 0 的数字")
		}
		if r.Cmp(maxRat(24)) > 0 {
			return errStr("加班折算基数不能超过 24 小时")
		}
	}
	// 工时统计：不足一个计工单位的处理方式。留空时创建用 ceil，编辑保留原值。
	if v := shiftInputString(in.RoundingMode); v != "" && !validRoundingMode(v) {
		return errStr("不足一个计工单位的处理方式不正确")
	}
	// 旧折天倍率：留空=1（不加成）；填了必须 ≥ 1。
	if v := shiftInputString(in.OvertimeMultiplier); v != "" {
		r, ok := parsePositiveRat(v)
		if !ok {
			return errStr("加班倍率必须是大于 0 的数字")
		}
		if r.Cmp(maxRat(10)) > 0 {
			return errStr("加班倍率不能超过 10")
		}
		if r.Cmp(new(big.Rat).SetInt64(1)) < 0 {
			return errStr("加班倍率不能小于 1")
		}
	}
	return nil
}

func createShiftRule(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		uid := ac.scopeUser()
		var in shiftRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if err := normalizeShiftInput(&in); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		var n int64
		db.Model(&ShiftRule{}).Where("user_id = ?", uid).Count(&n)
		if n >= maxShiftRules {
			response.ErrorBadRequest(c, "班次规则最多 20 条")
			return
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		roundingMode := shiftInputString(in.RoundingMode)
		if roundingMode == "" {
			roundingMode = RoundCeil
		}
		rule := ShiftRule{
			UserID: uid, Name: in.Name, HoursPerDay: strings.TrimSpace(in.HoursPerDay),
			StartTime: shiftInputString(in.StartTime), EndTime: shiftInputString(in.EndTime),
			OvertimeAfterHours: shiftInputString(in.OvertimeAfterHours), OvertimeMultiplier: shiftInputString(in.OvertimeMultiplier),
			OvertimeHoursPerDay: shiftInputString(in.OvertimeHoursPerDay), RoundingMode: roundingMode,
			Enabled: enabled, SortOrder: in.SortOrder,
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&rule).Error; err != nil {
				return err
			}
			return syncShiftRuleToBusinessRule(tx, &rule, uid)
		}); err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, gin.H{"rule": rule})
	}
}

func updateShiftRule(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		uid := ac.scopeUser()
		var rule ShiftRule
		if err := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).First(&rule).Error; err != nil {
			notFound(c, "班次规则不存在")
			return
		}
		var in shiftRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if err := normalizeShiftInput(&in); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		rule.Name = in.Name
		rule.HoursPerDay = strings.TrimSpace(in.HoursPerDay)
		if in.StartTime != nil {
			rule.StartTime = shiftInputString(in.StartTime)
		}
		if in.EndTime != nil {
			rule.EndTime = shiftInputString(in.EndTime)
		}
		if in.OvertimeAfterHours != nil {
			rule.OvertimeAfterHours = shiftInputString(in.OvertimeAfterHours)
		}
		if in.OvertimeMultiplier != nil {
			rule.OvertimeMultiplier = shiftInputString(in.OvertimeMultiplier)
		}
		if in.OvertimeHoursPerDay != nil {
			rule.OvertimeHoursPerDay = shiftInputString(in.OvertimeHoursPerDay)
		}
		if v := shiftInputString(in.RoundingMode); v != "" {
			rule.RoundingMode = v
		} else if rule.RoundingMode == "" {
			rule.RoundingMode = RoundCeil
		}
		if in.Enabled != nil {
			rule.Enabled = *in.Enabled
		}
		rule.SortOrder = in.SortOrder
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Save(&rule).Error; err != nil {
				return err
			}
			return syncShiftRuleToBusinessRule(tx, &rule, uid)
		}); err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, gin.H{"rule": rule})
	}
}

func deleteShiftRule(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		uid := ac.scopeUser()
		var rule ShiftRule
		if err := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).First(&rule).Error; err != nil {
			notFound(c, "班次规则不存在")
			return
		}
		// 已用过的规则不硬删：历史记录里有 ShiftRuleName 快照，但直接删会让
		// 「按班次统计」失去归类。改成停用即可，用户仍可新建同名的。
		var used int64
		db.Model(&WorkRecord{}).Where("user_id = ? AND shift_rule_id = ?", uid, rule.ID).Count(&used)
		if used > 0 {
			rule.Enabled = false
			if err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Save(&rule).Error; err != nil {
					return err
				}
				return syncShiftRuleToBusinessRule(tx, &rule, uid)
			}); err != nil {
				response.ErrorInternal(c, "停用失败")
				return
			}
			response.Success(c, gin.H{"disabled": true})
			return
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			var br BusinessRule
			if err := tx.Where("user_id = ? AND source_shift_rule_id = ?", uid, rule.ID).First(&br).Error; err == nil {
				before := businessRuleAuditJSON(&br)
				br.Enabled = false
				br.Version++
				br.UpdatedBy = uid
				br.SourceShiftRuleID = nil
				if err := tx.Save(&br).Error; err != nil {
					return err
				}
				if err := recordBusinessRuleAudit(tx, br.ID, uid, "shift_delete", before, businessRuleAuditJSON(&br)); err != nil {
					return err
				}
			}
			return tx.Delete(&rule).Error
		}); err != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		response.Success(c, nil)
	}
}
