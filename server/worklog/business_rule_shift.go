package worklog

import (
	"encoding/json"
	"fmt"
	"sort"

	"gorm.io/gorm"
)

func shiftRuleParams(r *ShiftRule) map[string]interface{} {
	return map[string]interface{}{
		"hours_per_day": r.HoursPerDay, "overtime_hours_per_day": r.OvertimeHoursPerDay,
		"rounding_mode": r.RoundingMode, "overtime_after_hours": r.OvertimeAfterHours,
		"overtime_multiplier": r.OvertimeMultiplier, "start_time": r.StartTime, "end_time": r.EndTime,
	}
}

func syncShiftRuleToBusinessRule(db *gorm.DB, r *ShiftRule, actor ...uint) error {
	actorUID := r.UserID
	if len(actor) > 0 && actor[0] > 0 {
		actorUID = actor[0]
	}
	params, _ := json.Marshal(shiftRuleParams(r))
	var rule BusinessRule
	err := db.Where("user_id = ? AND source_shift_rule_id = ?", r.UserID, r.ID).First(&rule).Error
	if err == gorm.ErrRecordNotFound {
		rule = BusinessRule{UserID: r.UserID, RuleType: RuleTypeShiftConversion, Name: r.Name, ScopeType: RuleScopeGlobal, ParamsJSON: string(params), Priority: 0, Enabled: r.Enabled, Version: 1, SourceShiftRuleID: &r.ID, CreatedBy: actorUID, UpdatedBy: actorUID}
		if err := db.Create(&rule).Error; err != nil {
			return err
		}
		if len(actor) > 0 && actor[0] > 0 {
			return recordBusinessRuleAudit(db, rule.ID, actorUID, "shift_create", "", businessRuleAuditJSON(&rule))
		}
		return nil
	}
	if err != nil {
		return err
	}
	if rule.ParamsJSON != string(params) || rule.Enabled != r.Enabled || rule.Name != r.Name {
		before := businessRuleAuditJSON(&rule)
		rule.Name = r.Name
		rule.ParamsJSON = string(params)
		rule.Enabled = r.Enabled
		rule.Version++
		rule.UpdatedBy = actorUID
		if err := db.Save(&rule).Error; err != nil {
			return err
		}
		return recordBusinessRuleAudit(db, rule.ID, actorUID, "shift_sync", before, businessRuleAuditJSON(&rule))
	}
	return nil
}

func shiftRuleFromBusinessRule(db *gorm.DB, rule *BusinessRule, uid uint) (*ShiftRule, error) {
	var p map[string]interface{}
	_ = json.Unmarshal([]byte(rule.ParamsJSON), &p)
	var sr ShiftRule
	if rule.SourceShiftRuleID != nil {
		if err := db.Where("id = ? AND user_id = ?", *rule.SourceShiftRuleID, rule.UserID).First(&sr).Error; err != nil {
			return nil, err
		}
	} else {
		sr = ShiftRule{UserID: rule.UserID}
	}
	sr.Name = rule.Name
	sr.HoursPerDay = ruleString(p, "hours_per_day")
	sr.OvertimeHoursPerDay = ruleString(p, "overtime_hours_per_day")
	sr.RoundingMode = ruleString(p, "rounding_mode")
	sr.OvertimeAfterHours = ruleString(p, "overtime_after_hours")
	sr.OvertimeMultiplier = ruleString(p, "overtime_multiplier")
	sr.StartTime = ruleString(p, "start_time")
	sr.EndTime = ruleString(p, "end_time")
	sr.Enabled = rule.Enabled
	if sr.ID == 0 {
		if err := db.Create(&sr).Error; err != nil {
			return nil, err
		}
		rule.SourceShiftRuleID = &sr.ID
		if err := db.Model(rule).Update("source_shift_rule_id", sr.ID).Error; err != nil {
			return nil, err
		}
	} else if err := db.Save(&sr).Error; err != nil {
		return nil, err
	}
	return &sr, nil
}

func shiftRuleFromBusinessRuleView(br *BusinessRule) *ShiftRule {
	var p map[string]interface{}
	_ = json.Unmarshal([]byte(br.ParamsJSON), &p)
	sr := &ShiftRule{UserID: br.UserID, Name: br.Name, Enabled: br.Enabled}
	if br.SourceShiftRuleID != nil {
		sr.ID = *br.SourceShiftRuleID
	}
	sr.HoursPerDay = ruleString(p, "hours_per_day")
	sr.OvertimeHoursPerDay = ruleString(p, "overtime_hours_per_day")
	sr.RoundingMode = ruleString(p, "rounding_mode")
	sr.OvertimeAfterHours = ruleString(p, "overtime_after_hours")
	sr.OvertimeMultiplier = ruleString(p, "overtime_multiplier")
	sr.StartTime = ruleString(p, "start_time")
	sr.EndTime = ruleString(p, "end_time")
	return sr
}

func businessRuleMatchesRecord(br *BusinessRule, teamID *uint, projectID, workerID *uint, date string) bool {
	if date != "" && br.EffectiveFrom != "" && date < br.EffectiveFrom {
		return false
	}
	if date != "" && br.EffectiveTo != "" && date > br.EffectiveTo {
		return false
	}
	switch br.ScopeType {
	case RuleScopeGlobal:
		return true
	case RuleScopeTeam:
		return teamID != nil && br.TeamID != nil && *teamID == *br.TeamID
	case RuleScopeProject:
		return projectID != nil && br.ScopeID != nil && *projectID == *br.ScopeID
	case RuleScopeWorker:
		return workerID != nil && br.ScopeID != nil && *workerID == *br.ScopeID
	default:
		return false
	}
}

func loadBusinessRuleForRecord(db *gorm.DB, uid uint, teamID *uint, ruleID uint, projectID, workerID *uint, date string) (*BusinessRule, error) {
	var br BusinessRule
	if err := db.Where("user_id = ? AND id = ? AND rule_type = ? AND enabled = ?", uid, ruleID, RuleTypeShiftConversion, true).First(&br).Error; err != nil {
		return nil, fmt.Errorf("工时规则不存在或已停用")
	}
	if !businessRuleMatchesRecord(&br, teamID, projectID, workerID, date) {
		return nil, fmt.Errorf("该工时规则在当前工地、工人或日期不可用")
	}
	return &br, nil
}

func businessRuleForShiftRule(db *gorm.DB, uid uint, teamID *uint, projectID, workerID *uint, date string, sr *ShiftRule) (*BusinessRule, error) {
	var linked []BusinessRule
	if err := db.Where("user_id = ? AND source_shift_rule_id = ?", uid, sr.ID).Find(&linked).Error; err != nil {
		return nil, err
	}
	if len(linked) == 0 {
		return nil, nil
	}
	var candidates []BusinessRule
	for i := range linked {
		if linked[i].Enabled && businessRuleMatchesRecord(&linked[i], teamID, projectID, workerID, date) {
			candidates = append(candidates, linked[i])
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("该班次规则在当前作用域或日期不可用")
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if ruleScopeRank(candidates[i].ScopeType) != ruleScopeRank(candidates[j].ScopeType) {
			return ruleScopeRank(candidates[i].ScopeType) > ruleScopeRank(candidates[j].ScopeType)
		}
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority > candidates[j].Priority
		}
		if candidates[i].Version != candidates[j].Version {
			return candidates[i].Version > candidates[j].Version
		}
		return candidates[i].ID > candidates[j].ID
	})
	br := candidates[0]
	*sr = *shiftRuleFromBusinessRuleView(&br)
	return &br, nil
}

func migratePhotoRuleSlotIDs(db *gorm.DB) error {
	var rules []BusinessRule
	if err := db.Where("rule_type = ?", RuleTypePhotoAttendance).Find(&rules).Error; err != nil {
		return err
	}
	for i := range rules {
		var params map[string]interface{}
		if err := json.Unmarshal([]byte(rules[i].ParamsJSON), &params); err != nil {
			return err
		}
		slots, _ := params["slots"].([]interface{})
		changed := false
		for idx, it := range slots {
			m, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			if ruleString(m, "id") != "" {
				continue
			}
			id := PhotoSlotMorning
			if idx == 1 {
				id = PhotoSlotAfternoon
			} else if idx >= 2 {
				id = fmt.Sprintf("custom_%d", idx+1)
			}
			m["id"] = id
			changed = true
		}
		if err := validateBusinessRuleParams(RuleTypePhotoAttendance, params); err != nil {
			return fmt.Errorf("拍照规则 %d 场次校验失败: %w", rules[i].ID, err)
		}
		if changed {
			raw, err := json.Marshal(params)
			if err != nil {
				return err
			}
			if err := db.Model(&rules[i]).Update("params_json", string(raw)).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
func migrateShiftRulesToBusinessRules(db *gorm.DB) error {
	var rules []ShiftRule
	if err := db.Find(&rules).Error; err != nil {
		return err
	}
	for i := range rules {
		if err := syncShiftRuleToBusinessRule(db, &rules[i]); err != nil {
			return err
		}
	}
	return nil
}
