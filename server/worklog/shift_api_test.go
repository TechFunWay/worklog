// shift_api_test.go — 小时折天的接口级测试（v0.7.3）。
//
// 覆盖：班次规则 CRUD 与校验、记工落库金额与折合天数、加班、
// 统计口径（Days 记折合天数、Hours 记原始工时，不重复计算）。
package worklog

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// mustOKData 断言成功但容忍 data 为 null（删除类接口）。
func mustOKData(t *testing.T, w *httptest.ResponseRecorder, out map[string]interface{}, ctx string) {
	t.Helper()
	if w.Code != http.StatusOK || out["code"].(float64) != 0 {
		t.Fatalf("%s: http=%d body=%s", ctx, w.Code, w.Body.String())
	}
}

// mustCreateRule 建一条班次规则，返回 id。
func mustCreateRule(t *testing.T, r *gin.Engine, body map[string]interface{}) uint {
	t.Helper()
	w, out := doReq(r, http.MethodPost, "/api/worklog/shift-rules", 1, body)
	data := mustOK(t, w, out, "创建班次")
	return uint(data["rule"].(map[string]interface{})["id"].(float64))
}

// mustCreateWorker 建一个日薪 300 元的工人，返回 id。
func mustCreateWorker(t *testing.T, r *gin.Engine) uint {
	t.Helper()
	w, out := doReq(r, http.MethodPost, "/api/worklog/workers", 1,
		map[string]interface{}{"name": "张三", "daily_wage_cents": 30000})
	data := mustOK(t, w, out, "创建工人")
	return uint(data["id"].(float64))
}

// mustCreateHour2Day 建一条小时折天记工。
func mustCreateHour2Day(t *testing.T, r *gin.Engine, wid, ruleID uint, date, hours string) map[string]interface{} {
	t.Helper()
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": date, "type": "hour2day",
		"quantity": hours, "shift_rule_id": ruleID, "unit_price_cents": 30000,
	})
	return mustOK(t, w, out, "创建小时折天记工")
}

// TestShiftRuleCRUD 班次规则增删改查。
func TestShiftRuleCRUD(t *testing.T) {
	r, _ := setupTest(t)

	id := mustCreateRule(t, r, map[string]interface{}{"name": "白班", "hours_per_day": "8"})

	// 列表
	w, out := doReq(r, http.MethodGet, "/api/worklog/shift-rules", 1, nil)
	data := mustOK(t, w, out, "班次列表")
	if n := len(data["rules"].([]interface{})); n != 1 {
		t.Fatalf("应有 1 条班次，实际 %d", n)
	}

	// 改为 7.5 小时
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/shift-rules/%d", id), 1,
		map[string]interface{}{"name": "白班", "hours_per_day": "7.5"})
	data = mustOK(t, w, out, "修改班次")
	if got := data["rule"].(map[string]interface{})["hours_per_day"]; got != "7.5" {
		t.Fatalf("折算基数应改为 7.5，实际 %v", got)
	}

	// 删除（未使用 → 硬删）
	w, out = doReq(r, http.MethodDelete, fmt.Sprintf("/api/worklog/shift-rules/%d", id), 1, nil)
	mustOKData(t, w, out, "删除班次")
	w, out = doReq(r, http.MethodGet, "/api/worklog/shift-rules", 1, nil)
	data = mustOK(t, w, out, "删除后列表")
	if n := len(data["rules"].([]interface{})); n != 0 {
		t.Fatalf("删除后应为空，实际 %d", n)
	}
}

// TestShiftRuleValidation 非法折算基数必须被拒绝。
func TestShiftRuleValidation(t *testing.T) {
	r, _ := setupTest(t)
	bad := []map[string]interface{}{
		{"name": "", "hours_per_day": "8"},    // 空名称
		{"name": "白班", "hours_per_day": "0"},  // 0 小时
		{"name": "白班", "hours_per_day": "25"}, // 超过 24
		{"name": "白班", "hours_per_day": "abc"},
		{"name": "白班", "hours_per_day": "8", "start_time": "08:00"}, // 起止只填一半
	}
	for _, body := range bad {
		w, out := doReq(r, http.MethodPost, "/api/worklog/shift-rules", 1, body)
		if w.Code == http.StatusOK && out["code"].(float64) == 0 {
			t.Fatalf("应拒绝：%v", body)
		}
	}
}

// TestHour2DayRecordAmount 落库金额与折合天数正确。
func TestHour2DayRecordAmount(t *testing.T) {
	r, _ := setupTest(t)
	wid := mustCreateWorker(t, r)
	white := mustCreateRule(t, r, map[string]interface{}{"name": "白班", "hours_per_day": "8"})
	night := mustCreateRule(t, r, map[string]interface{}{"name": "夜班", "hours_per_day": "6"})

	// 白班 8h：300 元，折合 1 天
	rec := mustCreateHour2Day(t, r, wid, white, "2026-11-01", "8")
	recData := rec
	if got := int64(recData["amount_cents"].(float64)); got != 30000 {
		t.Fatalf("白班 8h 应得 30000 分，实际 %d", got)
	}
	if got := recData["converted_days"]; got != "1" {
		t.Fatalf("白班 8h 折合天数应为 1，实际 %v", got)
	}

	// 夜班 4h（基数 6）：2/3 天 × 300 = 200 元
	rec2 := mustCreateHour2Day(t, r, wid, night, "2026-11-01", "4")
	rec2Data := rec2
	if got := int64(rec2Data["amount_cents"].(float64)); got != 20000 {
		t.Fatalf("夜班 4h 应得 20000 分，实际 %d", got)
	}
	if got := rec2Data["converted_days"]; got != "0.6667" {
		t.Fatalf("夜班 4h 折合天数应为 0.6667，实际 %v", got)
	}
	if got := rec2Data["shift_rule_name"]; got != "夜班" {
		t.Fatalf("班次名称快照应为 夜班，实际 %v", got)
	}
}

// TestHour2DayOvertimeRecord 加班部分体现在落库金额里。
func TestHour2DayOvertimeRecord(t *testing.T) {
	r, _ := setupTest(t)
	wid := mustCreateWorker(t, r)
	rule := mustCreateRule(t, r, map[string]interface{}{
		"name": "白班", "hours_per_day": "8",
		"overtime_after_hours": "8", "overtime_multiplier": "1.5",
	})

	// 10h：基础 10/8 天 = 375 元 + 加班 2/8 天 × 1.5 = 112.5 元 → 487.5 元
	rec := mustCreateHour2Day(t, r, wid, rule, "2026-11-02", "10")
	data := rec
	if got := int64(data["amount_cents"].(float64)); got != 48750 {
		t.Fatalf("10h 含加班应得 48750 分，实际 %d", got)
	}
	if got := data["overtime_days"]; got != "0.25" {
		t.Fatalf("加班折合天数应为 0.25，实际 %v", got)
	}
}

// TestHour2DayRequiresShiftRule 不传班次必须报错。
func TestHour2DayRequiresShiftRule(t *testing.T) {
	r, _ := setupTest(t)
	wid := mustCreateWorker(t, r)
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-11-03", "type": "hour2day",
		"quantity": "8", "unit_price_cents": 30000,
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("小时折天缺班次应被拒绝")
	}
}

// TestHour2DayStatsDaysAndHours 统计口径：Days 记折合天数，Hours 记原始工时。
func TestHour2DayStatsDaysAndHours(t *testing.T) {
	r, _ := setupTest(t)
	wid := mustCreateWorker(t, r)
	white := mustCreateRule(t, r, map[string]interface{}{"name": "白班", "hours_per_day": "8"})
	night := mustCreateRule(t, r, map[string]interface{}{"name": "夜班", "hours_per_day": "6"})

	// 连续 3 天：白班 8h + 夜班 4h
	for i := 1; i <= 3; i++ {
		date := fmt.Sprintf("2026-11-0%d", i)
		mustCreateHour2Day(t, r, wid, white, date, "8")
		mustCreateHour2Day(t, r, wid, night, date, "4")
	}

	// 月度统计：折合 5 天、原始 36 小时、工资 1500 元
	w, out := doReq(r, http.MethodGet, "/api/worklog/stats/monthly?year=2026&month=11", 1, nil)
	data := mustOK(t, w, out, "月度统计")
	rows := data["rows"].([]interface{})
	if len(rows) != 1 {
		t.Fatalf("应有 1 行统计，实际 %d", len(rows))
	}
	row := rows[0].(map[string]interface{})
	if got := row["days"].(float64); got != 5 {
		t.Fatalf("折合天数应为 5，实际 %v", got)
	}
	if got := row["hours"].(float64); got != 36 {
		t.Fatalf("原始工时应为 36，实际 %v", got)
	}
	if got := int64(row["work_amount_cents"].(float64)); got != 150000 {
		t.Fatalf("工资应为 150000 分（1500 元），实际 %d", got)
	}
}
