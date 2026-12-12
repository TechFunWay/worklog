package worklog

import (
	"net/http"
	"testing"
)

// TestLeaderCannotEditArchiveOrMoney 锁死 2026-12-12 的权限收紧：
// 使用指南的权限表写明组长「档案 / 统计 / 导出：查看为主」「结算：只查看」，
// 所以工人档案、工地、计件项目、借支这些写操作必须只给老板。
func TestLeaderCannotEditArchiveOrMoney(t *testing.T) {
	r, db := setupTest(t)
	team := xtNewTeam(t, db, 1, "收紧班组", true)
	_ = xtJoinAs(t, db, team, 2, RoleLeader, "组长甲")
	_ = xtJoinAs(t, db, team, 3, RoleWorker, "员工乙")

	cases := []struct {
		name   string
		method string
		path   string
		body   map[string]interface{}
	}{
		{"组长不能建工人", http.MethodPost, "/api/worklog/workers", map[string]interface{}{"name": "组长自建"}},
		{"组长不能建工地", http.MethodPost, "/api/worklog/projects", map[string]interface{}{"name": "组长自建工地"}},
		{"组长不能建计件项目", http.MethodPost, "/api/worklog/piece-items", map[string]interface{}{"name": "组长自建件", "unit": "件", "unit_price_cents": 100}},
		{"组长不能记借支", http.MethodPost, "/api/worklog/advances", map[string]interface{}{"worker_id": 1, "date": "2047-01-05", "amount_cents": 1000, "method": "cash"}},
	}
	for _, c := range cases {
		w, out := doReq(r, c.method, c.path, 2, c.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s 应为 403，实际 %d %v", c.name, w.Code, out)
		}
	}

	// 对照：老板同样操作可以成功（确认不是把接口整体关死）
	if w, out := doReq(r, http.MethodPost, "/api/worklog/projects", 1, map[string]interface{}{"name": "老板工地"}); w.Code != http.StatusOK {
		t.Fatalf("老板建工地失败：%d %v", w.Code, out)
	}
}

// TestLeaderRecordIgnoresClientPrice 锁死「组长记工不能自带单价/补贴/扣款」：
// 否则「不能改工人档案工资」会被「记工时手填一个更高的价」绕过。
func TestLeaderRecordIgnoresClientPrice(t *testing.T) {
	r, db := setupTest(t)
	team := xtNewTeam(t, db, 1, "记工班组", true)
	worker := xtJoinAs(t, db, team, 2, RoleLeader, "组长乙")
	if err := db.Model(&Worker{}).Where("id = ?", worker.ID).Update("daily_wage_cents", 30000).Error; err != nil {
		t.Fatal(err)
	}
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 2, map[string]interface{}{
		"worker_id": worker.ID, "date": "2047-02-03", "type": "day", "quantity": "1",
		"unit_price_cents": 99900, "subsidy_cents": 10000,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("组长记工失败：%d %v", w.Code, out)
	}
	var rec WorkRecord
	if err := db.Where("worker_id = ? AND date = ?", worker.ID, "2047-02-03").First(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.UnitPriceCents != 30000 {
		t.Fatalf("组长自带单价应被忽略并回落到档案价 30000，实际 %d", rec.UnitPriceCents)
	}
	if rec.SubsidyCents != 0 {
		t.Fatalf("组长不应能自带补贴，实际 %d", rec.SubsidyCents)
	}
}

// TestLeaderCannotApproveOwnRecord 锁死「不能自记自审」。
func TestLeaderCannotApproveOwnRecord(t *testing.T) {
	r, db := setupTest(t)
	team := xtNewTeam(t, db, 1, "自审班组", true)
	minion := xtJoinAs(t, db, team, 2, RoleLeader, "组长丙")

	rec := WorkRecord{
		UserID: 1, WorkerID: minion.ID, Date: "2047-02-04", Type: TypeDay,
		Quantity: "1", UnitPriceCents: 30000, AmountCents: 30000,
		Status: RecordStatusPending, CreatedBy: 2,
	}
	if err := db.Create(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if w, out := doReq(r, http.MethodPost, "/api/worklog/review/approve", 2, map[string]interface{}{"ids": []uint{rec.ID}}); w.Code == http.StatusOK {
		t.Fatalf("组长不应能审核自己提交的记录：%d %v", w.Code, out)
	}
	if w2, out2 := doReq(r, http.MethodPost, "/api/worklog/review/approve", 1, map[string]interface{}{"ids": []uint{rec.ID}}); w2.Code != http.StatusOK {
		t.Fatalf("老板审核失败：%d %v", w2.Code, out2)
	}
}
