// shift.go — 班次规则与「小时折天」计价（v0.7.3）。
//
// 粉丝场景：单价按天算，工时按小时统计再折合天数。白班 8 小时算一天，
// 夜班 6 小时算一天；一天上 12 小时（白 8 + 夜 4），连续 3 天 =
// 白班 24h÷8 = 3 天 + 夜班 12h÷6 = 2 天 = 5 天，按 5 × 日单价 结算。
//
// 为什么不按小时计价：时薪 = 日薪÷8 会出现 37.5 这种小数，粉丝不接受。
//
// 精度：全程 big.Rat 有理数运算，只在最后一步四舍五入到分。
// 折合天数落库保留 4 位小数（足以表达 1/6、1/8 这类分数），
// 但**金额一律用未截断的精确分数算**，不读 ConvertedDays 的近似值。
package worklog

import (
	"fmt"
	"math/big"
	"strings"
)

// TypeHour2Day 小时折天：数量填「原始工时」，单价用日单价，
// 实际工钱 = (工时 ÷ 折算基数) × 日单价。
const TypeHour2Day = "hour2day"

// 折合天数落库保留 4 位小数：1/6 = 0.1667、1/8 = 0.125 都能精确表达；
// 再长的循环小数对「天」这个单位没有意义，且金额不依赖它。
const convertedDaysScale = 4

// hoursPerDayRat 解析班次的折算基数（小时/天）。必须 > 0。
func hoursPerDayRat(s string) (*big.Rat, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("折算基数不能为空")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() <= 0 {
		return nil, fmt.Errorf("折算基数必须是大于 0 的数字")
	}
	// 上限 24 小时/天：超过一天显然是把天数填反了。
	if r.Cmp(new(big.Rat).SetInt64(24)) > 0 {
		return nil, fmt.Errorf("折算基数不能超过 24 小时")
	}
	return r, nil
}

// convertHoursToDays 把工时按折算基数折成天数（精确分数，不截断）。
// 调用方拿到的 *big.Rat 直接参与金额计算，保证不丢精度。
func convertHoursToDays(hours, hoursPerDay *big.Rat) (*big.Rat, error) {
	if hoursPerDay == nil || hoursPerDay.Sign() <= 0 {
		return nil, fmt.Errorf("折算基数必须是大于 0 的数字")
	}
	return new(big.Rat).Quo(hours, hoursPerDay), nil
}

// formatDays 把折合天数格式化成落库文本（保留 4 位小数，去掉尾随 0）。
func formatDays(r *big.Rat) string {
	s := r.FloatString(convertedDaysScale)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

// ratToCents 精确分数 → 分，四舍五入（0.5 向远离零方向）。
// 与 computeAmountCents 同一口径，避免两处舍入方式不一致。
func ratToCents(r *big.Rat) int64 {
	s := r.FloatString(0)
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || !n.IsInt64() {
		return 0
	}
	return n.Int64()
}

// computeHour2DayWage 小时折天的工钱（分）。
//
//	折合天数 = 工时 ÷ 折算基数
//	基础工钱 = 折合天数 × 日单价
//	加班部分：当天工时超过 overtimeAfter 的小时数，按 (超出工时 ÷ 折算基数) × 日单价 × 倍率 另加
//
// 加班与基础工钱分开算再相加，最后一次性四舍五入，避免两次舍入误差叠加。
func computeHour2DayWage(hours, hoursPerDay *big.Rat, dayPriceCents int64,
	overtimeAfter *big.Rat, overtimeMultiplier *big.Rat) (wage int64, baseDays, overtimeDays *big.Rat, err error) {
	baseDays, err = convertHoursToDays(hours, hoursPerDay)
	if err != nil {
		return 0, nil, nil, err
	}
	total := new(big.Rat).Mul(baseDays, new(big.Rat).SetInt64(dayPriceCents))

	overtimeDays = new(big.Rat)
	if overtimeAfter != nil && overtimeAfter.Sign() > 0 && overtimeMultiplier != nil && overtimeMultiplier.Sign() > 0 {
		extra := new(big.Rat).Sub(hours, overtimeAfter)
		if extra.Sign() > 0 {
			overtimeDays, err = convertHoursToDays(extra, hoursPerDay)
			if err != nil {
				return 0, nil, nil, err
			}
			// 倍率 > 1 才加成：等于 1 时与基础工钱同价，另加一份即可。
			if overtimeMultiplier.Cmp(new(big.Rat).SetInt64(1)) > 0 {
				ot := new(big.Rat).Mul(overtimeDays, new(big.Rat).SetInt64(dayPriceCents))
				ot.Mul(ot, overtimeMultiplier)
				total.Add(total, ot)
			}
		}
	}
	s := total.FloatString(0)
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || !n.IsInt64() {
		return 0, nil, nil, fmt.Errorf("折天工钱超出范围，请调整工时、折算基数或单价")
	}
	return n.Int64(), baseDays, overtimeDays, nil
}
