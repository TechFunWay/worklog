// shift_test.go — 小时折天计价的单元测试（v0.7.3）。
//
// 重点保护三件事：
//  1. 金额精度：工时÷基数除不尽时，不能因为提前截断天数而少算钱；
//  2. 粉丝口径：白班 8h=1天、夜班 6h=1天，24h白+12h夜 = 5 天；
//  3. 加班与跨零点：起止时间跨零点算 8 小时，超出阈值部分按倍率另算。
package worklog

import (
	"math/big"
	"testing"
)

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("bad rat: " + s)
	}
	return r
}

// TestConvertHoursToDays 折合天数必须是精确分数，不能提前截断。
func TestConvertHoursToDays(t *testing.T) {
	cases := []struct {
		name        string
		hours       string
		hoursPerDay string
		wantDays    string
	}{
		{"白班 8h 满一天", "8", "8", "1"},
		{"夜班 6h 满一天", "6", "6", "1"},
		{"夜班 4h 三分之二天", "4", "6", "2/3"},
		{"白班 24h 三天", "24", "8", "3"},
		{"夜班 12h 两天", "12", "6", "2"},
		{"半天 4h", "4", "8", "1/2"},
		{"7.5h 基数", "15", "7.5", "2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := convertHoursToDays(rat(c.hours), rat(c.hoursPerDay))
			if err != nil {
				t.Fatalf("意外错误: %v", err)
			}
			want := rat(c.wantDays)
			if got.Cmp(want) != 0 {
				t.Fatalf("%s 小时 ÷ %s = %s，期望 %s", c.hours, c.hoursPerDay, got.RatString(), want.RatString())
			}
		})
	}
}

// TestHour2DayWageFanScenario 粉丝原例：白班 8h=1天、夜班 6h=1天，
// 连续 3 天每天 12h（白 8 + 夜 4），合计 24h 白 + 12h 夜 = 3 + 2 = 5 天。
func TestHour2DayWageFanScenario(t *testing.T) {
	daily := int64(30000) // 300 元

	// 白班 3 条：每条 8h
	whiteWage := int64(0)
	whiteDays := new(big.Rat)
	for i := 0; i < 3; i++ {
		w, base, _, err := computeHour2DayWage(rat("8"), rat("8"), daily, nil, nil)
		if err != nil {
			t.Fatalf("白班计算失败: %v", err)
		}
		whiteWage += w
		whiteDays.Add(whiteDays, base)
	}
	if whiteDays.Cmp(rat("3")) != 0 {
		t.Fatalf("白班折合天数应为 3，实际 %s", whiteDays.RatString())
	}
	if whiteWage != 3*daily {
		t.Fatalf("白班工资应为 %d，实际 %d", 3*daily, whiteWage)
	}

	// 夜班 3 条：每条 4h（基数 6）
	nightWage := int64(0)
	nightDays := new(big.Rat)
	for i := 0; i < 3; i++ {
		w, base, _, err := computeHour2DayWage(rat("4"), rat("6"), daily, nil, nil)
		if err != nil {
			t.Fatalf("夜班计算失败: %v", err)
		}
		nightWage += w
		nightDays.Add(nightDays, base)
	}
	if nightDays.Cmp(rat("2")) != 0 {
		t.Fatalf("夜班折合天数应为 2，实际 %s", nightDays.RatString())
	}
	if nightWage != 2*daily {
		t.Fatalf("夜班工资应为 %d，实际 %d", 2*daily, nightWage)
	}

	totalDays := new(big.Rat).Add(whiteDays, nightDays)
	if totalDays.Cmp(rat("5")) != 0 {
		t.Fatalf("合计折合天数应为 5，实际 %s", totalDays.RatString())
	}
	if whiteWage+nightWage != 5*daily {
		t.Fatalf("合计工资应为 %d，实际 %d", 5*daily, whiteWage+nightWage)
	}
}

// TestHour2DayWageRounding 除不尽时只能四舍五入一次，不能因天数截断而少算。
func TestHour2DayWageRounding(t *testing.T) {
	daily := int64(30000)
	cases := []struct {
		hours     string
		base      string
		wantCents int64
	}{
		// 5h ÷ 6 = 5/6 天 × 300 元 = 250 元
		{"5", "6", 25000},
		// 7h ÷ 6 = 7/6 天 × 300 元 = 350 元
		{"7", "6", 35000},
		// 3h ÷ 8 = 3/8 天 × 300 元 = 112.5 元
		{"3", "8", 11250},
		// 1h ÷ 6 = 1/6 天 × 300 元 = 50 元
		{"1", "6", 5000},
		// 5h ÷ 8 = 5/8 天 × 300 元 = 187.5 元
		{"5", "8", 18750},
	}
	for _, c := range cases {
		t.Run(c.hours+"h/"+c.base+"h", func(t *testing.T) {
			got, _, _, err := computeHour2DayWage(rat(c.hours), rat(c.base), daily, nil, nil)
			if err != nil {
				t.Fatalf("计算失败: %v", err)
			}
			if got != c.wantCents {
				t.Fatalf("%sh ÷ %sh × 300元 = %d 分，期望 %d 分", c.hours, c.base, got, c.wantCents)
			}
		})
	}
}

// TestHour2DayOvertime 加班：超过阈值的工时按倍率另算。
func TestHour2DayOvertime(t *testing.T) {
	daily := int64(30000)
	// 白班基数 8h，当天干 10h，超过 8h 的 2h 按 1.5 倍
	// 基础：10/8 天 = 1.25 天 × 300 = 375 元
	// 加班：2/8 天 = 0.25 天 × 300 × 1.5 = 112.5 元
	// 合计：487.5 元
	wage, base, ot, err := computeHour2DayWage(rat("10"), rat("8"), daily, rat("8"), rat("1.5"))
	if err != nil {
		t.Fatalf("计算失败: %v", err)
	}
	if base.Cmp(rat("5/4")) != 0 {
		t.Fatalf("基础折合天数应为 5/4，实际 %s", base.RatString())
	}
	if ot.Cmp(rat("1/4")) != 0 {
		t.Fatalf("加班折合天数应为 1/4，实际 %s", ot.RatString())
	}
	if wage != 48750 {
		t.Fatalf("工资应为 48750 分，实际 %d", wage)
	}

	// 没超过阈值时不产生加班
	wage2, _, ot2, err := computeHour2DayWage(rat("7"), rat("8"), daily, rat("8"), rat("1.5"))
	if err != nil {
		t.Fatalf("计算失败: %v", err)
	}
	if ot2.Sign() != 0 {
		t.Fatalf("未超阈值不该有加班，实际 %s", ot2.RatString())
	}
	if wage2 != 26250 { // 7/8 × 300 = 262.5 元
		t.Fatalf("工资应为 26250 分，实际 %d", wage2)
	}
}

// TestShiftHoursBetween 起止时间算工时，含跨零点。
func TestShiftHoursBetween(t *testing.T) {
	cases := []struct {
		start, end string
		wantHours  string
	}{
		{"08:00", "17:00", "9"},
		{"08:00", "12:00", "4"},
		// 夜班跨零点：18:00 到次日 02:00 = 8 小时
		{"18:00", "02:00", "8"},
		{"22:00", "06:00", "8"},
		// 起止相同视为整 24 小时
		{"08:00", "08:00", "24"},
		// 半小时精度
		{"08:00", "08:30", "1/2"},
	}
	for _, c := range cases {
		t.Run(c.start+"-"+c.end, func(t *testing.T) {
			got, err := shiftHoursBetween(c.start, c.end)
			if err != nil {
				t.Fatalf("计算失败: %v", err)
			}
			if got.Cmp(rat(c.wantHours)) != 0 {
				t.Fatalf("%s-%s = %s 小时，期望 %s", c.start, c.end, got.RatString(), c.wantHours)
			}
		})
	}
}

// TestHoursPerDayValidation 折算基数必须 > 0 且 ≤ 24。
func TestHoursPerDayValidation(t *testing.T) {
	bad := []string{"", "0", "-1", "25", "abc", "100"}
	for _, s := range bad {
		if _, err := hoursPerDayRat(s); err == nil {
			t.Fatalf("折算基数 %q 应被拒绝", s)
		}
	}
	good := []string{"1", "6", "7.5", "8", "12", "24"}
	for _, s := range good {
		if _, err := hoursPerDayRat(s); err != nil {
			t.Fatalf("折算基数 %q 应被接受，实际 %v", s, err)
		}
	}
}

// TestFormatDays 折合天数落库文本：保留 4 位、去尾零。
func TestFormatDays(t *testing.T) {
	cases := []struct{ in, want string }{
		{"3", "3"},
		{"1/2", "0.5"},
		{"2/3", "0.6667"},
		{"1/8", "0.125"},
		{"5/4", "1.25"},
	}
	for _, c := range cases {
		if got := formatDays(rat(c.in)); got != c.want {
			t.Fatalf("%s → %s，期望 %s", c.in, got, c.want)
		}
	}
}

// TestRatToCentsRounding 四舍五入到分：0.5 向远离零方向。
func TestRatToCentsRounding(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"100", 100},
		{"100.4", 100},
		{"100.5", 101},
		{"100.6", 101},
	}
	for _, c := range cases {
		if got := ratToCents(rat(c.in)); got != c.want {
			t.Fatalf("%s → %d，期望 %d", c.in, got, c.want)
		}
	}
}
