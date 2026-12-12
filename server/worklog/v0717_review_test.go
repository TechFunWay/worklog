package worklog

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"smallgo/server/database"
)

// TestBatchEntrySkipListTruncatedAndAudited 锁死 v0.7.17 七维复查「看边界」项：
// 200 人整批里可能跳掉上百个名字，直接拼进提示会在手机端撑出半屏，
// 因此回报给前端的名单必须截断，完整名单进审计日志。
func TestBatchEntrySkipListTruncatedAndAudited(t *testing.T) {
	r, db := setupTest(t)
	pw, po := doReq(r, http.MethodPost, "/api/worklog/piece-items", 1, map[string]interface{}{"name": "截断件", "unit": "件", "unit_price_cents": 1000})
	pd := mustOK(t, pw, po, "创建计件项目")
	pid := uint(pd["id"].(float64))
	const n = 30
	ids := make([]uint, 0, n)
	for i := 0; i < n; i++ {
		w, o := doReq(r, http.MethodPost, "/api/worklog/workers", 1, map[string]interface{}{"name": fmt.Sprintf("截断工%02d", i), "daily_wage_cents": 30000})
		d := mustOK(t, w, o, "创建工人")
		ids = append(ids, uint(d["id"].(float64)))
	}
	rows := make([]interface{}, 0, n)
	for _, id := range ids {
		rows = append(rows, map[string]interface{}{"worker_id": id, "quantity": "7"})
	}
	w1, o1 := doReq(r, http.MethodPost, "/api/worklog/records/batch", 1, map[string]interface{}{"piece_item_id": pid, "date": "2042-02-02", "rows": rows})
	mustOK(t, w1, o1, "首批批量报工")
	// 只改最后一个数量：前面 29 个都是重复行
	rows2 := make([]interface{}, 0, n)
	for i, id := range ids {
		q := "7"
		if i == n-1 {
			q = "9"
		}
		rows2 = append(rows2, map[string]interface{}{"worker_id": id, "quantity": q})
	}
	w2, o2 := doReq(r, http.MethodPost, "/api/worklog/records/batch", 1, map[string]interface{}{"piece_item_id": pid, "date": "2042-02-02", "rows": rows2})
	res := mustOK(t, w2, o2, "部分重复批量报工")
	if got := int(res["skipped"].(float64)); got != n-1 {
		t.Fatalf("应回报跳过 %d 行，实际 %d", n-1, got)
	}
	skipNames, _ := res["skipped_names"].(string)
	if len([]rune(skipNames)) > 120 {
		t.Fatalf("跳过名单未截断，长度 %d：%s", len([]rune(skipNames)), skipNames)
	}
	if !strings.Contains(skipNames, "等") {
		t.Fatalf("截断后应带「等 N 人」口径，实际 %q", skipNames)
	}
	var auditRow database.AuditLog
	if err := db.Where("action = ?", "worklog_batch_skip_duplicate").Order("id DESC").First(&auditRow).Error; err != nil {
		t.Fatalf("缺少跳过重复行的审计记录: %v", err)
	}
	if !strings.Contains(auditRow.Detail, "skipped=29") || !strings.Contains(auditRow.Detail, "fresh=1") {
		t.Fatalf("审计未写清跳过与新增数量: %q", auditRow.Detail)
	}
}

// TestListAdvancesAmountTotalIsFilteredScope 锁死 v0.7.17 七维复查「对需求/看边界」项：
// 借支页「筛选合计」必须是筛选范围内的总额，不能只加当前页，否则翻页后金额变小会误导班组长。
func TestListAdvancesAmountTotalIsFilteredScope(t *testing.T) {
	r, _ := setupTest(t)
	ww, wo := doReq(r, http.MethodPost, "/api/worklog/workers", 1, map[string]interface{}{"name": "合计工人", "daily_wage_cents": 30000})
	wd := mustOK(t, ww, wo, "创建工人")
	wid := uint(wd["id"].(float64))
	// 25 笔每笔 1000 分：超过默认页大小，旧实现只会加出 20000 分
	for i := 0; i < 25; i++ {
		w, o := doReq(r, http.MethodPost, "/api/worklog/advances", 1, map[string]interface{}{
			"worker_id": wid, "date": fmt.Sprintf("2042-03-%02d", (i%28)+1), "amount_cents": 1000, "method": "cash",
		})
		mustOK(t, w, o, "创建借支")
	}
	// 再加一笔别的工人的，验证按工人筛选时不会串号
	wx, wxo := doReq(r, http.MethodPost, "/api/worklog/workers", 1, map[string]interface{}{"name": "另一工人", "daily_wage_cents": 30000})
	otherID := uint(mustOK(t, wx, wxo, "创建另一工人")["id"].(float64))
	w, o := doReq(r, http.MethodPost, "/api/worklog/advances", 1, map[string]interface{}{"worker_id": otherID, "date": "2042-03-02", "amount_cents": 5000, "method": "cash"})
	mustOK(t, w, o, "创建他人借支")
	wa, oa := doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/advances?page=1&page_size=20&worker_id=%d", wid), 1, nil)
	data := mustOK(t, wa, oa, "借支列表")
	if items, _ := data["items"].([]interface{}); len(items) != 20 {
		t.Fatalf("第一页应为 20 条，实际 %d", len(items))
	}
	if got := data["amount_total_cents"].(float64); got != 25000 {
		t.Fatalf("按工人筛选的合计应为 25000 分（25 笔），实际 %v", got)
	}
	wb, ob := doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/advances?page=2&page_size=20&worker_id=%d", wid), 1, nil)
	data2 := mustOK(t, wb, ob, "借支第二页")
	if got := data2["amount_total_cents"].(float64); got != 25000 {
		t.Fatalf("第二页合计必须与第一页一致，实际 %v", got)
	}
	// 日期筛选同样生效
	we, oe := doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/advances?worker_id=%d&start=2042-03-01&end=2042-03-03", wid), 1, nil)
	dataE := mustOK(t, we, oe, "按日期筛选")
	if got := dataE["amount_total_cents"].(float64); got != 3000 {
		t.Fatalf("03-01~03-03 应合计 3000 分，实际 %v", got)
	}
}
