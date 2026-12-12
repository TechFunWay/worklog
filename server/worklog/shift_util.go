// shift_util.go — 班次校验与时间计算的小工具。
package worklog

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// errStr 让 normalizeShiftInput 能返回简单错误，避免每处都写 errors.New。
func errStr(msg string) error { return fmt.Errorf("%s", msg) }

// maxRat 生成「上限」用的有理数，便于和用户输入直接比较。
func maxRat(v int64) *big.Rat { return new(big.Rat).SetInt64(v) }

// parsePositiveRat 解析一个 > 0 的有理数（最多两位小数）。
func parsePositiveRat(s string) (*big.Rat, bool) {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	if !ok || r.Sign() <= 0 {
		return nil, false
	}
	if r.Denom().Cmp(new(big.Int).SetInt64(100)) > 0 {
		return nil, false
	}
	return r, true
}

var clockRe = regexp.MustCompile(`^([01]?[0-9]|2[0-3]):([0-5][0-9])$`)

// validClock 校验 HH:MM（00:00–23:59）。
func validClock(s string) bool { return clockRe.MatchString(strings.TrimSpace(s)) }

// clockMinutes 把 HH:MM 转成当天分钟数。调用前须已通过 validClock。
func clockMinutes(s string) int {
	parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(parts) != 2 {
		return 0
	}
	h, m := 0, 0
	fmt.Sscanf(parts[0], "%d", &h)
	fmt.Sscanf(parts[1], "%d", &m)
	return h*60 + m
}

// shiftHoursBetween 按起止时间算工时（小时，精确分数）。
// 结束时间 ≤ 开始时间时视为跨零点（如 18:00–02:00 = 8 小时）。
// 相等视为 24 小时（整班到整班）。
func shiftHoursBetween(start, end string) (*big.Rat, error) {
	if !validClock(start) || !validClock(end) {
		return nil, fmt.Errorf("起止时间格式应为 HH:MM")
	}
	sm, em := clockMinutes(start), clockMinutes(end)
	diff := em - sm
	if diff < 0 {
		diff += 24 * 60
	} else if diff == 0 {
		diff = 24 * 60
	}
	return new(big.Rat).SetFrac64(int64(diff), 60), nil
}
