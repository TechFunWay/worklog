package worklog

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"gorm.io/gorm"
)

func sameRuleIdentity(in *recordInput, old *WorkRecord) bool {
	if in.RuleID != nil {
		return old.RuleID != nil && *in.RuleID == *old.RuleID
	}
	if in.ShiftRuleID != nil {
		return old.ShiftRuleID != nil && *in.ShiftRuleID == *old.ShiftRuleID
	}
	return old.RuleID == nil && old.ShiftRuleID == nil
}

var snapshotNumberPattern = regexp.MustCompile(`^\d{1,12}(\.\d{1,8})?$`)

func sameRatText(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if len(a) > 21 || len(b) > 21 || !snapshotNumberPattern.MatchString(a) || !snapshotNumberPattern.MatchString(b) {
		return false
	}
	ra, oka := new(big.Rat).SetString(a)
	rb, okb := new(big.Rat).SetString(b)
	return oka && okb && ra.Cmp(rb) == 0
}

// preserveUnchangedRuleSnapshot 仅当规则与工时输入都没变时保留历史折算结果，
// 避免老板只改备注/补贴就被当前规则重算工资。单价变化时按原天数重算工钱。

func canPreserveRuleSnapshot(old *WorkRecord, in *recordInput) bool {
	if old == nil || old.Type != in.Type || !sameRuleIdentity(in, old) {
		return false
	}
	switch old.Type {
	case TypeHour2DaySplit:
		overtime := strings.TrimSpace(in.OvertimeHours)
		if overtime == "" {
			overtime = "0"
		}
		return sameRatText(in.NormalHours, old.NormalHours) && sameRatText(overtime, old.OvertimeHours)
	case TypeHour2Day:
		return sameRatText(in.Quantity, old.Quantity)
	default:
		return false
	}
}

func validatePreservedRuleInput(db *gorm.DB, uid uint, in *recordInput, rec *WorkRecord, old *WorkRecord, worker Worker, project *Project) error {
	rates := effectiveRates(db, uid, worker, project, in.Date)
	price := int64(0)
	if in.UnitPriceCents != nil {
		price = *in.UnitPriceCents
	} else {
		price = rates.Daily
	}
	if price <= 0 || price > maxUnitPriceCents {
		return fmt.Errorf("请填写正确的日单价")
	}
	subsidy := int64(0)
	if in.SubsidyCents != nil {
		subsidy = *in.SubsidyCents
	} else if rates.Subsidy > 0 {
		if (old.Type == TypeHour2DaySplit && old.TotalDays >= 1) || (old.Type == TypeHour2Day && parseFloat(old.Quantity) >= 1) {
			subsidy = rates.Subsidy
		}
	}
	deduct := int64(0)
	if in.DeductCents != nil {
		deduct = *in.DeductCents
	}
	if subsidy < 0 || subsidy > maxSubsidyCents || deduct < 0 || deduct > maxDeductCents {
		return fmt.Errorf("补贴或扣款金额不正确")
	}
	rec.Quantity = old.Quantity
	rec.UnitPriceCents = price
	rec.SubsidyCents = subsidy
	rec.SubsidyNote = limitRunes(strings.TrimSpace(in.SubsidyNote), 40)
	if subsidy == 0 && deduct == 0 {
		rec.SubsidyNote = ""
	}
	rec.DeductCents = deduct
	if err := preserveUnchangedRuleSnapshot(rec, *old, in); err != nil {
		return err
	}
	if rec.AmountCents < 0 {
		return fmt.Errorf("扣款大于工钱，请改用借支或结算调整项记录")
	}
	return nil
}
func preserveUnchangedRuleSnapshot(rec *WorkRecord, old WorkRecord, in *recordInput) error {
	if rec.Type != old.Type || !sameRuleIdentity(in, &old) {
		return nil
	}
	switch old.Type {
	case TypeHour2DaySplit:
		if !sameRatText(in.NormalHours, old.NormalHours) || !sameRatText(in.OvertimeHours, old.OvertimeHours) {
			return nil
		}
		rec.ShiftRuleID, rec.ShiftRuleName = old.ShiftRuleID, old.ShiftRuleName
		rec.HoursPerDay, rec.ConvertedDays = old.HoursPerDay, old.ConvertedDays
		rec.OvertimeHours, rec.OvertimeDays, rec.OvertimeMultiplier = old.OvertimeHours, old.OvertimeDays, old.OvertimeMultiplier
		rec.NormalHours, rec.NormalHoursPerDay, rec.OvertimeHoursPerDay = old.NormalHours, old.NormalHoursPerDay, old.OvertimeHoursPerDay
		rec.NormalDays, rec.OvertimeDayCount, rec.TotalDays, rec.RoundingMode = old.NormalDays, old.OvertimeDayCount, old.TotalDays, old.RoundingMode
		rec.RuleID, rec.RuleVersion, rec.RuleSnapshot = old.RuleID, old.RuleVersion, old.RuleSnapshot
		// 天数可能是 0.5 的整数倍（按半天计），用精确有理数算工钱并四舍五入到分。
		wage, err := computeAmountCentsChecked(new(big.Rat).SetFloat64(old.TotalDays), rec.UnitPriceCents)
		if err != nil {
			return err
		}
		rec.WageCents = wage
	case TypeHour2Day:
		if !sameRatText(in.Quantity, old.Quantity) {
			return nil
		}
		rec.ShiftRuleID, rec.ShiftRuleName = old.ShiftRuleID, old.ShiftRuleName
		rec.HoursPerDay, rec.ConvertedDays = old.HoursPerDay, old.ConvertedDays
		rec.OvertimeHours, rec.OvertimeDays, rec.OvertimeMultiplier = old.OvertimeHours, old.OvertimeDays, old.OvertimeMultiplier
		rec.RuleID, rec.RuleVersion, rec.RuleSnapshot = old.RuleID, old.RuleVersion, old.RuleSnapshot
		if rec.UnitPriceCents == old.UnitPriceCents {
			rec.WageCents = old.WageCents
		} else if old.UnitPriceCents > 0 {
			ratio := new(big.Rat).SetFrac64(old.WageCents, old.UnitPriceCents)
			wage, err := ratToCentsChecked(new(big.Rat).Mul(ratio, new(big.Rat).SetInt64(rec.UnitPriceCents)))
			if err != nil {
				return err
			}
			rec.WageCents = wage
		}
	default:
		return nil
	}
	total, err := checkedAmountTotal(rec.WageCents, rec.SubsidyCents, rec.DeductCents)
	if err != nil {
		return err
	}
	rec.AmountCents = total
	return nil
}
