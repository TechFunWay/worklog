package worklog

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
)

// fetchRecordDayCounts 调 GET /records/day-counts，并把 days 解成结构体切片。
func fetchRecordDayCounts(t *testing.T, r *gin.Engine, uid int, query string) []recordDayCountRow {
	t.Helper()
	w, out := doReq(r, http.MethodGet, "/api/worklog/records/day-counts"+query, uid, nil)
	data := mustOK(t, w, out, "record day counts"+query)
	raw, err := json.Marshal(data["days"])
	if err != nil {
		t.Fatalf("marshal days: %v", err)
	}
	var rows []recordDayCountRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("unmarshal days: %v", err)
	}
	return rows
}

func createRecordForTest(t *testing.T, r *gin.Engine, workerID uint, date string, projectID *uint, typ string) uint {
	t.Helper()
	body := map[string]interface{}{
		"worker_id": workerID,
		"date":      date,
		"type":      typ,
		"quantity":  "1",
	}
	if typ == TypeRest {
		body["quantity"] = "0"
	}
	if projectID != nil {
		body["project_id"] = *projectID
	}
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, body)
	data := mustOK(t, w, out, "create record "+date)
	return uint(data["id"].(float64))
}

func requireDayCount(t *testing.T, rows []recordDayCountRow, i int, date string, workers, records int) {
	t.Helper()
	if i >= len(rows) {
		t.Fatalf("day-counts 第 %d 行缺失（期望 %s），实际 %+v", i, date, rows)
	}
	if rows[i].Date != date || rows[i].WorkerCount != workers || rows[i].RecordCount != records {
		t.Fatalf("day-counts 第 %d 行 = %+v，期望 date=%s worker=%d record=%d", i, rows[i], date, workers, records)
	}
}

// TestRecordDayCountsAggregationAndFilters 覆盖：按人去重、同日多笔、待审计入、驳回排除、
// 休息计入、工地上下文（全部 / 指定 / 未分工地）、日期范围校验与跨用户隔离。
func TestRecordDayCountsAggregationAndFilters(t *testing.T) {
	r, db := setupTest(t)
	w1 := uint(seedWorker(t, r, "张三", 30000, 3000)["id"].(float64))
	w2 := uint(seedWorker(t, r, "李四", 30000, 3000)["id"].(float64))

	w, out := doReq(r, http.MethodPost, "/api/worklog/projects", 1, map[string]interface{}{"name": "工地A"})
	pA := uint(mustOK(t, w, out, "create project A")["id"].(float64))
	w, out = doReq(r, http.MethodPost, "/api/worklog/projects", 1, map[string]interface{}{"name": "工地B"})
	pB := uint(mustOK(t, w, out, "create project B")["id"].(float64))

	// 9/1：同一工人两笔 + 另一工人一笔 → 2 人 3 笔。
	createRecordForTest(t, r, w1, "2026-09-01", &pA, TypeDay)
	createRecordForTest(t, r, w1, "2026-09-01", &pA, TypeDay)
	createRecordForTest(t, r, w2, "2026-09-01", &pA, TypeDay)
	// 9/2：一条待审 → 仍算已经记工。
	pendingID := createRecordForTest(t, r, w1, "2026-09-02", &pA, TypeDay)
	if err := db.Model(&WorkRecord{}).Where("id = ?", pendingID).Update("status", RecordStatusPending).Error; err != nil {
		t.Fatalf("mark pending: %v", err)
	}
	// 9/3：休息记录也是记工；未分工地。
	createRecordForTest(t, r, w2, "2026-09-03", nil, TypeRest)
	// 9/4：w1 被驳回不计，w2 已审核计 1 人。
	rejectedID := createRecordForTest(t, r, w1, "2026-09-04", &pA, TypeDay)
	if err := db.Model(&WorkRecord{}).Where("id = ?", rejectedID).Update("status", RecordStatusRejected).Error; err != nil {
		t.Fatalf("mark rejected: %v", err)
	}
	createRecordForTest(t, r, w2, "2026-09-04", &pA, TypeDay)
	// 9/5：工地 B；9/20 在查询区间外。
	createRecordForTest(t, r, w1, "2026-09-05", &pB, TypeDay)
	createRecordForTest(t, r, w1, "2026-09-20", nil, TypeDay)

	rows := fetchRecordDayCounts(t, r, 1, "?start=2026-09-01&end=2026-09-05")
	if len(rows) != 5 {
		t.Fatalf("全部工地应返回 5 天，实际 %d: %+v", len(rows), rows)
	}
	requireDayCount(t, rows, 0, "2026-09-01", 2, 3)
	requireDayCount(t, rows, 1, "2026-09-02", 1, 1)
	requireDayCount(t, rows, 2, "2026-09-03", 1, 1)
	requireDayCount(t, rows, 3, "2026-09-04", 1, 1)
	requireDayCount(t, rows, 4, "2026-09-05", 1, 1)

	// 指定工地 A：只留 A 的日期；未分工地只留 9/3。
	rows = fetchRecordDayCounts(t, r, 1, "?start=2026-09-01&end=2026-09-05&project_id="+itoa(int(pA)))
	if len(rows) != 3 {
		t.Fatalf("工地 A 应返回 3 天，实际 %d: %+v", len(rows), rows)
	}
	requireDayCount(t, rows, 0, "2026-09-01", 2, 3)
	requireDayCount(t, rows, 1, "2026-09-02", 1, 1)
	requireDayCount(t, rows, 2, "2026-09-04", 1, 1)
	rows = fetchRecordDayCounts(t, r, 1, "?start=2026-09-01&end=2026-09-05&project_id=none")
	if len(rows) != 1 {
		t.Fatalf("未分工地应返回 1 天，实际 %d: %+v", len(rows), rows)
	}
	requireDayCount(t, rows, 0, "2026-09-03", 1, 1)

	// 跨用户隔离：uid 2 的数据集为空。
	rows = fetchRecordDayCounts(t, r, 2, "?start=2026-09-01&end=2026-09-05")
	if len(rows) != 0 {
		t.Fatalf("其他用户不应看到别人的每日人数: %+v", rows)
	}

	// 校验：缺参数 / 起止倒置 / 日期非法 / 工地非法都要 400。
	for _, q := range []string{
		"?start=2026-09-01",
		"?start=2026-09-05&end=2026-09-01",
		"?start=2026-13-01&end=2026-13-02",
		"?start=2026-09-01&end=2026-09-05&project_id=abc",
	} {
		w, _ := doReq(r, http.MethodGet, "/api/worklog/records/day-counts"+q, 1, nil)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("非法查询 %s 应 400，实际 %d body=%s", q, w.Code, w.Body.String())
		}
	}
}

// TestRecordDayCountsWorkerScope 覆盖员工角色只看自己：同一天班组里还有别人记工，
// 员工拿到的人数只能是 1；自己没有记工的日期不能出现。
func TestRecordDayCountsWorkerScope(t *testing.T) {
	r, db := setupTest(t)
	other := uint(seedWorker(t, r, "老板记的工人", 30000, 3000)["id"].(float64))
	createTestUser(t, db, 2, "worker1")

	w, out := doReq(r, http.MethodPost, "/api/worklog/teams", 1, map[string]interface{}{"name": "测试班组"})
	invite := mustOK(t, w, out, "create team")["invite_code"].(string)
	w, out = doReq(r, http.MethodPost, "/api/worklog/team/join", 2, map[string]interface{}{"invite_code": invite, "worker_name": "员工小王"})
	mustOK(t, w, out, "worker join team")
	w, out = doReq(r, http.MethodGet, "/api/worklog/me", 2, nil)
	selfID := uint(mustOK(t, w, out, "worker me")["self_worker_id"].(float64))
	// 加入班组时没有填单价；记工校验要求日薪 > 0，补一个档案日薪。
	if err := db.Model(&Worker{}).Where("id = ?", selfID).Update("daily_wage_cents", 30000).Error; err != nil {
		t.Fatalf("set worker wage: %v", err)
	}

	// 9/10：自己与别人都记了工；9/11：只有别人记了工。
	createRecordForTest(t, r, selfID, "2026-09-10", nil, TypeDay)
	createRecordForTest(t, r, other, "2026-09-10", nil, TypeDay)
	createRecordForTest(t, r, other, "2026-09-11", nil, TypeDay)

	rows := fetchRecordDayCounts(t, r, 2, "?start=2026-09-10&end=2026-09-11")
	if len(rows) != 1 {
		t.Fatalf("员工只应看到自己有记录的 1 天，实际 %+v", rows)
	}
	requireDayCount(t, rows, 0, "2026-09-10", 1, 1)

	// 老板视角仍是 2 人。
	rows = fetchRecordDayCounts(t, r, 1, "?start=2026-09-10&end=2026-09-11")
	if len(rows) != 2 {
		t.Fatalf("老板应看到 2 天，实际 %+v", rows)
	}
	requireDayCount(t, rows, 0, "2026-09-10", 2, 2)
	requireDayCount(t, rows, 1, "2026-09-11", 1, 1)
}
