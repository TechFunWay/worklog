package worklog

import (
	"fmt"
	"net/http"
	"testing"
)

// TestBatchEntryPartialDuplicateNoDoublePay 锁死 v0.7.17 修复：
// 批量报工只有一部分行与 15 秒内已提交的记录相同时，重复行必须跳过而不是再记一笔，
// 否则「漏了个人、改完数量又点一次提交」会把已报工人的工资翻倍。
func TestBatchEntryPartialDuplicateNoDoublePay(t *testing.T) {
	r, db := setupTest(t)
	ids := make([]uint, 0, 3)
	for _, n := range []string{"翻倍甲", "翻倍乙", "翻倍丙"} {
		w, out := doReq(r, http.MethodPost, "/api/worklog/workers", 1, map[string]interface{}{"name": n, "daily_wage_cents": 30000})
		d := mustOK(t, w, out, "创建工人 "+n)
		ids = append(ids, uint(d["id"].(float64)))
	}
	w, out := doReq(r, http.MethodPost, "/api/worklog/piece-items", 1, map[string]interface{}{"name": "翻倍件", "unit": "件", "unit_price_cents": 1000})
	pd := mustOK(t, w, out, "创建计件项目")
	pid := uint(pd["id"].(float64))
	const date = "2038-05-06"
	batch := func(qtyByWorker map[uint]string) map[string]interface{} {
		rows := make([]interface{}, 0, len(qtyByWorker))
		for id, q := range qtyByWorker {
			rows = append(rows, map[string]interface{}{"worker_id": id, "quantity": q})
		}
		w2, o2 := doReq(r, http.MethodPost, "/api/worklog/records/batch", 1, map[string]interface{}{"piece_item_id": pid, "date": date, "rows": rows})
		return mustOK(t, w2, o2, "批量报工")
	}
	first := batch(map[uint]string{ids[0]: "11", ids[1]: "12", ids[2]: "13"})
	if int(first["created"].(float64)) != 3 {
		t.Fatalf("首批应记 3 条，实际 %v", first["created"])
	}
	// 甲乙原样重复、丙改数量：只应新增丙这一条。
	second := batch(map[uint]string{ids[0]: "11", ids[1]: "12", ids[2]: "14"})
	if got := int(second["created"].(float64)); got != 1 {
		t.Fatalf("部分重复时只应新增 1 条，实际 %d", got)
	}
	if got := int(second["skipped"].(float64)); got != 2 {
		t.Fatalf("应回报跳过 2 条，实际 %d", got)
	}
	var count int64
	if err := db.Model(&WorkRecord{}).Where("date = ? AND piece_item_id = ?", date, pid).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Fatalf("落库应为 4 条（甲11 乙12 丙13 丙14），实际 %d", count)
	}
	var total int64
	if err := db.Model(&WorkRecord{}).Where("date = ? AND piece_item_id = ?", date, pid).Select("COALESCE(SUM(amount_cents),0)").Scan(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total != 50000 {
		t.Fatalf("应发合计应为 500 元（50000 分），实际 %d 分——工资被翻倍", total)
	}
	// 整批完全重复仍然拒绝。
	w3, o3 := doReq(r, http.MethodPost, "/api/worklog/records/batch", 1, map[string]interface{}{"piece_item_id": pid, "date": date, "rows": []interface{}{
		map[string]interface{}{"worker_id": ids[0], "quantity": "11"},
		map[string]interface{}{"worker_id": ids[1], "quantity": "12"},
		map[string]interface{}{"worker_id": ids[2], "quantity": "13"},
	}})
	_ = o3
	if w3.Code == http.StatusOK {
		t.Fatal("整批重复应被拒绝")
	}
	if fmt.Sprint(w3.Body.String()) == "" {
		t.Fatal("缺少拒绝原因")
	}
}
