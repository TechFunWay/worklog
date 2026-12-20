package worklog

import (
	"fmt"
	"net/http"
	"testing"
)

// GitHub issue #1：一个月 30 天里有 10 天是半天工量，工人记工应为 20 + 10×0.5 = 25 天。
// 老口径 ceil 会把每个 4h 记成 1 天，月度考勤/统计显示 30 天；新增「按半天计」后应为 25 天。
func TestHour2DaySplitHalfMode20FullPlus10HalfEquals25(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "半天工工人")
	ruleID := mustCreateRule(t, r, map[string]interface{}{
		"name": "8小时半天制", "hours_per_day": "8", "rounding_mode": "half",
	})
	var lastHalf map[string]interface{}
	for i := 0; i < 30; i++ {
		date := fmt.Sprintf("2026-11-%02d", i+1)
		hours := "8"
		if i >= 20 {
			hours = "4"
		}
		w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
			"worker_id": wid, "date": date, "type": TypeHour2DaySplit,
			"normal_hours": hours, "overtime_hours": "0", "shift_rule_id": ruleID, "unit_price_cents": 30000,
		})
		data := mustOK(t, w, out, "创建半天工时")
		if i >= 20 {
			lastHalf = data
		}
	}
	if lastHalf["total_days"].(float64) != 0.5 || lastHalf["normal_days"].(float64) != 0.5 {
		t.Fatalf("4h/8h 在半天制下应记 0.5 天，实际 total=%v normal=%v", lastHalf["total_days"], lastHalf["normal_days"])
	}
	if lastHalf["wage_cents"].(float64) != 15000 || lastHalf["amount_cents"].(float64) != 15000 {
		t.Fatalf("0.5 天 × 300 元应为 150 元，实际 wage=%v amount=%v", lastHalf["wage_cents"], lastHalf["amount_cents"])
	}

	w, out := doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/attendance?worker_id=%d&year=2026&month=11", wid), 1, nil)
	data := mustOK(t, w, out, "月度考勤")
	assertNum(t, data, "days", 25, "月度考勤合计")
	assertNum(t, data, "work_days", 25, "月度考勤计薪天数")
	// 合计金额：20 天×300 + 10×0.5×300 = 7500 元 = 750000 分
	assertNum(t, data, "amount_cents", 750000, "月度考勤金额")

	// 月度统计（/stats/monthly）也应是 25 天，而不是 30 天。
	w, out = doReq(r, http.MethodGet, "/api/worklog/stats/monthly?year=2026&month=11", 1, nil)
	data = mustOK(t, w, out, "月度统计")
	rows, _ := data["rows"].([]interface{})
	if len(rows) == 0 {
		t.Fatalf("月度统计无工人行: %v", data)
	}
	found := false
	for _, raw := range rows {
		row, _ := raw.(map[string]interface{})
		if uint(row["worker_id"].(float64)) == wid {
			assertNum(t, row, "days", 25, "月度统计工时")
			assertNum(t, row, "work_days", 25, "月度统计工日")
			// 出勤天数是「有出勤的自然日数」，30 天里有半天也算出勤 1 天——不是工量。
			assertNum(t, row, "attend_days", 30, "月度统计出勤天数")
			found = true
		}
	}
	if !found {
		t.Fatalf("月度统计里没找到该工人: %v", rows)
	}
}

// 默认的 ceil/floor/round 口径保持不变，避免影响存量用户的月结。
func TestHour2DaySplitLegacyRoundModesUnchanged(t *testing.T) {
	cases := []struct {
		mode string
		want float64
	}{
		{RoundCeil, 1}, {RoundFloor, 0}, {RoundNearest, 1},
	}
	for _, c := range cases {
		got, err := roundHoursToDays(rat("4"), rat("8"), c.mode)
		if err != nil || got != c.want {
			t.Fatalf("%s: got %v err %v, want %v", c.mode, got, err, c.want)
		}
	}
}
