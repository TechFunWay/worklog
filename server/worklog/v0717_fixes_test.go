package worklog

import (
	"fmt"
	"net/http"
	"testing"
)

// TestMonthlyStatsAttendDaysDistinctDates 锁死 v0.7.17 修复：
// 出勤自然日必须按 date 去重，不能因为复用带 GROUP BY 的查询而被压成 1 天。
func TestMonthlyStatsAttendDaysDistinctDates(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "跨天出勤工人")
	for _, d := range []string{"2034-04-02", "2034-04-05", "2034-04-11"} {
		w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
			"worker_id": wid, "date": d, "type": TypeHour, "quantity": "8", "unit_price_cents": 4000,
		})
		mustOK(t, w, out, "创建计时记录 "+d)
	}
	w, out := doReq(r, http.MethodGet, "/api/worklog/stats/monthly?year=2034&month=4", 1, nil)
	data := mustOK(t, w, out, "月度统计")
	rows, _ := data["rows"].([]interface{})
	if len(rows) != 1 {
		t.Fatalf("应当只有一行工人统计，实际 %d", len(rows))
	}
	row := rows[0].(map[string]interface{})
	if got := row["attend_days"].(float64); got != 3 {
		t.Fatalf("同月三个不同日期出勤应为 3 天，实际 %v", got)
	}
	if got := row["hours"].(float64); got != 24 {
		t.Fatalf("工时合计应为 24，实际 %v", got)
	}
	if got := row["attend_days"].(float64); got == 0 {
		t.Fatal("出勤天数为 0")
	}
}

// TestSettlementDetailIncludesWorkerNo 锁死 v0.7.17 修复：
// 详情接口曾把 item 拷进临时切片回填工号，导致返回的 worker_no 永远为空。
func TestSettlementDetailIncludesWorkerNo(t *testing.T) {
	r, _ := setupTest(t)
	w, out := doReq(r, http.MethodPost, "/api/worklog/workers", 1, map[string]interface{}{
		"name": "有工号的工人", "worker_no": "K99", "daily_wage_cents": 30000,
	})
	wdata := mustOK(t, w, out, "创工人")
	wid := uint(wdata["id"].(float64))
	w, out = doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2034-08-01", "type": TypeDay, "quantity": "1", "unit_price_cents": 30000,
	})
	mustOK(t, w, out, "记一笔点工")
	w, out = doReq(r, http.MethodPost, "/api/worklog/settlements", 1, map[string]interface{}{
		"worker_id": wid, "start": "2034-08-01", "end": "2034-08-31", "note": "工号回归",
	})
	sdata := mustOK(t, w, out, "生成结算单")
	sid := uint(sdata["id"].(float64))
	w, out = doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/settlements/%d", sid), 1, nil)
	detail := mustOK(t, w, out, "结算单详情")
	if got := detail["worker_no"]; got != "K99" {
		t.Fatalf("详情接口应回填工号 K99，实际 %#v", got)
	}
	// 列表同样要带工号
	w, out = doReq(r, http.MethodGet, "/api/worklog/settlements", 1, nil)
	ldata := mustOK(t, w, out, "结算单列表")
	items, _ := ldata["items"].([]interface{})
	if len(items) == 0 {
		t.Fatal("结算单列表为空")
	}
	var found bool
	for _, it := range items {
		m := it.(map[string]interface{})
		if uint(m["id"].(float64)) == sid && m["worker_no"] == "K99" {
			found = true
		}
	}
	if !found {
		t.Fatal("列表未回填工号")
	}
}
