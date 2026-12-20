package worklog

import (
	"fmt"
	"math/big"
	"net/http"
	"testing"
)

func TestRoundHoursToDaysModes(t *testing.T) {
	cases := []struct {
		hours, base, mode string
		want              float64
	}{
		{"7", "8", RoundCeil, 1},
		{"7", "8", RoundFloor, 0},
		{"7", "8", RoundNearest, 1},
		{"3", "8", RoundNearest, 0},
		{"8", "8", RoundFloor, 1},
		{"0", "8", RoundCeil, 0},
		// issue #1：按半天计——4h/8h=0.5 不再被 ceil 抹成 1 天。
		{"4", "8", RoundHalf, 0.5},
		{"1", "8", RoundHalf, 0.5},
		{"6", "8", RoundHalf, 1},
		{"8", "8", RoundHalf, 1},
		{"20", "8", RoundHalf, 2.5},
	}
	for _, c := range cases {
		t.Run(c.hours+"-"+c.mode, func(t *testing.T) {
			got, err := roundHoursToDays(rat(c.hours), rat(c.base), c.mode)
			if err != nil || got != c.want {
				t.Fatalf("roundHoursToDays(%s,%s,%s)=%v,%v, want %v", c.hours, c.base, c.mode, got, err, c.want)
			}
		})
	}
}

func TestComputeSplitWorkDays(t *testing.T) {
	normal, overtime, total, err := computeSplitWorkDays(rat("8"), rat("4"), rat("8"), rat("4"), RoundCeil)
	if err != nil || normal != 1 || overtime != 1 || total != 2 {
		t.Fatalf("正常8h+加班4h 应折算2天，实际 %v,%v,%v,%v", normal, overtime, total, err)
	}
	normal, overtime, total, err = computeSplitWorkDays(rat("10"), rat("0"), rat("8"), rat("4"), RoundCeil)
	if err != nil || normal != 2 || overtime != 0 || total != 2 {
		t.Fatalf("正常10h 应向上取整2天，实际 %v,%v,%v,%v", normal, overtime, total, err)
	}
}

func TestHour2DaySplitRecordAndDuplicate(t *testing.T) {
	r, db := setupTest(t)
	wid := photoTestWorker(t, r, "工时统计工人")
	pid := photoTestProject(t, r)
	ruleID := mustCreateRule(t, r, map[string]interface{}{
		"name": "8+4工时", "hours_per_day": "8", "overtime_hours_per_day": "4", "rounding_mode": "ceil",
	})

	payload := map[string]interface{}{
		"worker_id": wid, "project_id": pid, "date": "2026-12-08", "type": TypeHour2DaySplit,
		"normal_hours": "8", "overtime_hours": "4", "shift_rule_id": ruleID, "unit_price_cents": 30000,
	}
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, payload)
	data := mustOK(t, w, out, "创建工时统计")
	if data["total_days"].(float64) != 2 || data["normal_days"].(float64) != 1 || data["overtime_day_count"].(float64) != 1 {
		t.Fatalf("工时统计天数不对：%v", data)
	}
	if data["wage_cents"].(float64) != 60000 || data["amount_cents"].(float64) != 60000 {
		t.Fatalf("工时统计金额不对：%v", data)
	}
	if data["quantity"] != "12" || data["normal_hours"] != "8" || data["overtime_hours"] != "4" {
		t.Fatalf("工时统计原始工时不对：%v", data)
	}

	w, out = doReq(r, http.MethodPost, "/api/worklog/records", 1, payload)
	if w.Code != http.StatusConflict {
		t.Fatalf("同日同工地重复工时记录应返回 409，实际 %d %s", w.Code, w.Body.String())
	}

	recordID := uint(data["id"].(float64))
	payload["normal_hours"] = "10"
	payload["overtime_hours"] = "0"
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/records/%d", recordID), 1, payload)
	data = mustOK(t, w, out, "更新工时统计")
	if data["total_days"].(float64) != 2 || data["quantity"] != "10" {
		t.Fatalf("10h 向上取整应为2天，实际 %v", data)
	}

	w, out = doReq(r, http.MethodGet, "/api/worklog/attendance/grid?start=2026-12-08&end=2026-12-08", 1, nil)
	data = mustOK(t, w, out, "工时统计考勤网格")
	row := data["workers"].([]interface{})[0].(map[string]interface{})
	totals := row["totals"].(map[string]interface{})
	if totals["days"].(float64) != 2 || totals["hours"].(float64) != 10 || totals["amount_cents"].(float64) != 60000 {
		t.Fatalf("工时统计考勤汇总不对：%v", totals)
	}

	var count int64
	db.Model(&WorkRecord{}).Where("id = ?", recordID).Count(&count)
	if count != 1 {
		t.Fatalf("重复提交不应生成第二条记录，实际 %d", count)
	}
}

func TestShiftRuleUpdatePreservesRoundingMode(t *testing.T) {
	r, _ := setupTest(t)
	id := mustCreateRule(t, r, map[string]interface{}{
		"name": "保留取整", "hours_per_day": "8", "rounding_mode": "floor",
	})
	w, out := doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/shift-rules/%d", id), 1, map[string]interface{}{
		"name": "旧客户端编辑", "hours_per_day": "8",
	})
	data := mustOK(t, w, out, "旧客户端编辑班次")
	rule := data["rule"].(map[string]interface{})
	if rule["rounding_mode"] != RoundFloor {
		t.Fatalf("旧客户端未传 rounding_mode 时不应重置，实际 %v", rule["rounding_mode"])
	}
}

func TestHour2DaySplitEditKeepsSnapshotAfterRuleChange(t *testing.T) {
	r, db := setupTest(t)
	wid := photoTestWorker(t, r, "快照编辑工人")
	ruleID := mustCreateRule(t, r, map[string]interface{}{"name": "八小时", "hours_per_day": "8", "rounding_mode": "ceil"})
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-16", "type": TypeHour2DaySplit, "normal_hours": "8", "overtime_hours": "0", "shift_rule_id": ruleID, "unit_price_cents": 30000,
	})
	data := mustOK(t, w, out, "创建快照记录")
	id := uint(data["id"].(float64))
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/shift-rules/%d", ruleID), 1, map[string]interface{}{"name": "六小时", "hours_per_day": "6", "rounding_mode": "ceil"})
	mustOK(t, w, out, "修改班次")
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/records/%d", id), 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-16", "type": TypeHour2DaySplit, "normal_hours": "8", "overtime_hours": "0", "shift_rule_id": ruleID, "unit_price_cents": 30000, "note": "只改备注",
	})
	data = mustOK(t, w, out, "编辑快照记录")
	if data["normal_hours_per_day"] != "8" || data["total_days"].(float64) != 1 || data["wage_cents"].(float64) != 30000 {
		t.Fatalf("历史记录被新规则重算：%v", data)
	}
	var count int64
	db.Model(&WorkRecord{}).Where("id = ?", id).Count(&count)
	if count != 1 {
		t.Fatal("编辑不应新增记录")
	}
}

func TestHour2DayOverflowRejected(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "溢出工人")
	ruleID := mustCreateRule(t, r, map[string]interface{}{"name": "极小基数", "hours_per_day": "0.000001"})
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-23", "type": TypeHour2Day, "quantity": "1000000", "shift_rule_id": ruleID, "unit_price_cents": 1000000000,
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("旧折天工钱溢出应拒绝，不能静默生成 0 工资")
	}
}

func TestRecordUpdateRejectsStaleExpectedUpdatedAt(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "并发编辑工人")
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-28", "type": TypeDay, "quantity": "1", "unit_price_cents": 30000,
	})
	data := mustOK(t, w, out, "创建点工记录")
	id := uint(data["id"].(float64))
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/records/%d", id), 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-28", "type": TypeDay, "quantity": "1", "unit_price_cents": 99900, "expected_updated_at": "2000-01-01T00:00:00Z",
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("陈旧更新时间应返回冲突")
	}
}
func TestAmountOverflowGuards(t *testing.T) {
	const maxInt64 = int64(^uint64(0) >> 1)
	if _, err := checkedAmountTotal(maxInt64, 1, 0); err == nil {
		t.Fatal("工钱加补贴溢出必须拒绝")
	}
	if _, err := checkedAmountTotal(maxInt64, 0, -1); err == nil {
		t.Fatal("工钱减负数扣款溢出必须拒绝")
	}
	overflow := new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), 64))
	if _, err := ratToCentsChecked(overflow); err == nil {
		t.Fatal("有理数金额超出 int64 必须拒绝")
	}
}
func TestHour2DaySplitFloorCanProduceZero(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "向下取整工人")
	ruleID := mustCreateRule(t, r, map[string]interface{}{
		"name": "向下取整", "hours_per_day": "8", "rounding_mode": "floor",
	})
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-09", "type": TypeHour2DaySplit,
		"normal_hours": "7", "overtime_hours": "0", "shift_rule_id": ruleID, "unit_price_cents": 30000,
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("向下取整不足1天应拒绝计工")
	}
}
