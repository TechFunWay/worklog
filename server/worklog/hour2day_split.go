package worklog

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// formatDayCount 把天数转成展示文本：整数不带小数点，半天（0.5）等小数照实显示。
func formatDayCount(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

const (
	TypeHour2DaySplit = "hour2day_split"
	RoundCeil         = "ceil"
	RoundFloor        = "floor"
	RoundNearest      = "round"
	// RoundHalf 按半天计（GitHub issue #1）：以 0.5 天为一个计工单位，
	// 不足半天按半天。比如 8h=1天 时，4h 记 0.5 天，不再被 ceil 抹成 1 天。
	RoundHalf = "half"
)

func validRoundingMode(mode string) bool {
	return mode == RoundCeil || mode == RoundFloor || mode == RoundNearest || mode == RoundHalf
}

var workHoursPattern = regexp.MustCompile(`^\d{1,2}(\.\d{1,2})?$`)

// parseWorkHours 解析正常/加班工时：允许 0，最多 24 小时，0.25 小时步进。
func parseWorkHours(raw, label string, allowEmpty bool) (*big.Rat, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		if allowEmpty {
			return new(big.Rat), nil
		}
		return nil, fmt.Errorf("%s不能为空", label)
	}
	if len(s) > 5 || !workHoursPattern.MatchString(s) {
		return nil, fmt.Errorf("%s格式不正确", label)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return nil, fmt.Errorf("%s必须是大于或等于 0 的数字", label)
	}
	if r.Cmp(new(big.Rat).SetInt64(24)) > 0 {
		return nil, fmt.Errorf("%s不能超过 24 小时", label)
	}
	if r.Denom().Cmp(new(big.Int).SetInt64(4)) > 0 {
		return nil, fmt.Errorf("%s需为 0.25 小时的整数倍", label)
	}
	return r, nil
}

func normalizeWorkHours(r *big.Rat) string {
	if r == nil || r.Sign() == 0 {
		return "0"
	}
	return strings.TrimRight(strings.TrimRight(r.FloatString(2), "0"), ".")
}

// roundHoursToDays 把工时按折算基数转成整数天。三种模式都只处理正数。

func formatRatText(r *big.Rat) string {
	if r == nil {
		return ""
	}
	s := strings.TrimRight(r.FloatString(8), "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-" {
		return "0"
	}
	return s
}
// roundRatToInt64 把 big.Rat 取整（调用方已处理 ceil/round 的数值），
// 超出 int64 范围时返回错误。
func roundRatToInt64(q *big.Rat) (int64, error) {
	n := new(big.Int).Quo(q.Num(), q.Denom())
	if !n.IsInt64() {
		return 0, fmt.Errorf("折算天数超出范围")
	}
	return n.Int64(), nil
}

func roundHoursToDays(hours, hoursPerDay *big.Rat, mode string) (float64, error) {
	if hours == nil || hours.Sign() < 0 || hoursPerDay == nil || hoursPerDay.Sign() <= 0 {
		return 0, fmt.Errorf("工时或折算基数不正确")
	}
	if !validRoundingMode(mode) {
		return 0, fmt.Errorf("不足一个计工单位的处理方式不正确")
	}
	if hours.Sign() == 0 {
		return 0, nil
	}
	q := new(big.Rat).Quo(hours, hoursPerDay)
	switch mode {
	case RoundCeil:
		n := new(big.Int).Quo(q.Num(), q.Denom())
		if new(big.Int).Mod(q.Num(), q.Denom()).Sign() != 0 {
			n.Add(n, big.NewInt(1))
		}
		if !n.IsInt64() {
			return 0, fmt.Errorf("折算天数超出范围")
		}
		return float64(n.Int64()), nil
	case RoundFloor:
		n, err := roundRatToInt64(q)
		if err != nil {
			return 0, err
		}
		return float64(n), nil
	case RoundNearest:
		q.Add(q, new(big.Rat).SetFrac64(1, 2))
		n, err := roundRatToInt64(q)
		if err != nil {
			return 0, err
		}
		return float64(n), nil
	case RoundHalf:
		// 半天一个计工单位：把商放大 2 倍后向上取整，再折回天数（0.5 的整数倍）。
		q.Mul(q, new(big.Rat).SetInt64(2))
		n := new(big.Int).Quo(q.Num(), q.Denom())
		if new(big.Int).Mod(q.Num(), q.Denom()).Sign() != 0 {
			n.Add(n, big.NewInt(1))
		}
		if !n.IsInt64() {
			return 0, fmt.Errorf("折算天数超出范围")
		}
		return float64(n.Int64()) / 2, nil
	default:
		return 0, fmt.Errorf("不足一个计工单位的处理方式不正确")
	}
}

func computeSplitWorkDays(normalHours, overtimeHours, normalPerDay, overtimePerDay *big.Rat, mode string) (normalDays, overtimeDays, totalDays float64, err error) {
	normalDays, err = roundHoursToDays(normalHours, normalPerDay, mode)
	if err != nil {
		return 0, 0, 0, err
	}
	overtimeDays, err = roundHoursToDays(overtimeHours, overtimePerDay, mode)
	if err != nil {
		return 0, 0, 0, err
	}
	return normalDays, overtimeDays, normalDays + overtimeDays, nil
}
func validateHour2DaySplitInput(db *gorm.DB, uid uint, teamID *uint, in *recordInput, rec *WorkRecord, worker Worker, project *Project) error {
	var rule ShiftRule
	var br *BusinessRule
	var err error
	if in.RuleID != nil && *in.RuleID > 0 {
		br, err = loadBusinessRuleForRecord(db, uid, teamID, *in.RuleID, rec.ProjectID, &worker.ID, in.Date)
		if err != nil {
			return err
		}
		rule = *shiftRuleFromBusinessRuleView(br)
	} else {
		if in.ShiftRuleID == nil || *in.ShiftRuleID == 0 {
			return fmt.Errorf("工时统计需选择班次或工时规则")
		}
		if err := db.Where("user_id = ? AND id = ?", uid, *in.ShiftRuleID).First(&rule).Error; err != nil {
			return fmt.Errorf("班次规则不存在")
		}
		if !rule.Enabled {
			return fmt.Errorf("该班次已停用，请换一个")
		}
		br, err = businessRuleForShiftRule(db, uid, teamID, rec.ProjectID, &worker.ID, in.Date, &rule)
		if err != nil {
			return err
		}
	}
	normalHours, err := parseWorkHours(in.NormalHours, "正常工时", false)
	if err != nil {
		return err
	}
	overtimeHours, err := parseWorkHours(in.OvertimeHours, "加班工时", true)
	if err != nil {
		return err
	}
	totalHours := new(big.Rat).Add(normalHours, overtimeHours)
	if totalHours.Sign() <= 0 {
		return fmt.Errorf("正常工时和加班工时合计必须大于 0")
	}
	if totalHours.Cmp(new(big.Rat).SetInt64(24)) > 0 {
		return fmt.Errorf("正常工时和加班工时合计不能超过 24 小时")
	}
	normalPerDay, err := hoursPerDayRat(rule.HoursPerDay)
	if err != nil {
		return fmt.Errorf("班次折算基数不正确：%s", err.Error())
	}
	overtimePerDay := normalPerDay
	if strings.TrimSpace(rule.OvertimeHoursPerDay) != "" {
		overtimePerDay, err = hoursPerDayRat(rule.OvertimeHoursPerDay)
		if err != nil {
			return fmt.Errorf("加班折算基数不正确：%s", err.Error())
		}
	}
	mode := strings.TrimSpace(rule.RoundingMode)
	if mode == "" {
		mode = RoundCeil
	}
	normalDays, overtimeDays, totalDays, err := computeSplitWorkDays(normalHours, overtimeHours, normalPerDay, overtimePerDay, mode)
	if err != nil {
		return err
	}
	if totalDays <= 0 {
		return fmt.Errorf("当前工时不足一个计工单位，按所设取整规则不计工，请调整工时或取整方式")
	}

	rates := effectiveRates(db, uid, worker, project, in.Date)
	price := int64(0)
	if in.UnitPriceCents != nil {
		price = *in.UnitPriceCents
	} else {
		price = rates.Daily
	}
	if price <= 0 {
		return fmt.Errorf("请填写大于 0 的日单价")
	}
	if price > maxUnitPriceCents {
		return fmt.Errorf("单价过大，请核对")
	}

	subsidy := int64(0)
	if in.SubsidyCents != nil {
		subsidy = *in.SubsidyCents
	} else if rates.Subsidy > 0 && totalDays >= 1 {
		subsidy = rates.Subsidy
	}
	deduct := int64(0)
	if in.DeductCents != nil {
		deduct = *in.DeductCents
	}
	if subsidy < 0 || subsidy > maxSubsidyCents {
		return fmt.Errorf("补贴金额不正确")
	}
	if deduct < 0 || deduct > maxDeductCents {
		return fmt.Errorf("扣款金额不正确")
	}
	// issue #1：半天制下 totalDays 是 0.5 的整数倍，工钱用 big.Rat 精确算并四舍五入到分。
	wage, err := computeAmountCentsChecked(new(big.Rat).SetFloat64(totalDays), price)
	if err != nil {
		return fmt.Errorf("工钱超出范围")
	}
	total, err := checkedAmountTotal(wage, subsidy, deduct)
	if err != nil {
		return err
	}
	if total < 0 {
		return fmt.Errorf("扣款大于工钱，请改用借支或结算调整项记录")
	}

	rec.NormalHours = normalizeWorkHours(normalHours)
	rec.OvertimeHours = normalizeWorkHours(overtimeHours)
	rec.NormalHoursPerDay = strings.TrimSpace(rule.HoursPerDay)
	if strings.TrimSpace(rule.OvertimeHoursPerDay) == "" {
		rec.OvertimeHoursPerDay = rec.NormalHoursPerDay
	} else {
		rec.OvertimeHoursPerDay = strings.TrimSpace(rule.OvertimeHoursPerDay)
	}
	rec.NormalDays = normalDays
	rec.OvertimeDayCount = overtimeDays
	rec.TotalDays = totalDays
	rec.RoundingMode = mode
	rec.Quantity = normalizeWorkHours(new(big.Rat).Add(normalHours, overtimeHours))
	rec.UnitPriceCents = price
	rec.WageCents = wage
	rec.SubsidyCents = subsidy
	rec.SubsidyNote = limitRunes(strings.TrimSpace(in.SubsidyNote), 40)
	if subsidy == 0 && deduct == 0 {
		rec.SubsidyNote = ""
	}
	rec.DeductCents = deduct
	rec.AmountCents = total
	sid := rule.ID
	rec.ShiftRuleID = &sid
	rec.ShiftRuleName = rule.Name
	rec.RuleID, rec.RuleVersion, rec.RuleSnapshot = ruleSnapshotFields(br)
	return nil
}
func findHour2DaySplitRecord(db *gorm.DB, uid, workerID uint, date string, projectID *uint, excludeID uint) (*WorkRecord, error) {
	q := db.Where("user_id = ? AND worker_id = ? AND date = ? AND type = ?", uid, workerID, date, TypeHour2DaySplit)
	if projectID == nil {
		q = q.Where("project_id IS NULL")
	} else {
		q = q.Where("project_id = ?", *projectID)
	}
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	var rec WorkRecord
	if err := q.First(&rec).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &rec, nil
}
