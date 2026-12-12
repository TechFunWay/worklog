package worklog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
)

func photoTestWorker(t *testing.T, r *gin.Engine, name string) uint {
	t.Helper()
	w, out := doReq(r, http.MethodPost, "/api/worklog/workers", 1, map[string]interface{}{
		"name": name, "daily_wage_cents": 30000,
	})
	data := mustOK(t, w, out, "创建工人")
	return uint(data["id"].(float64))
}

func photoTestProject(t *testing.T, r *gin.Engine) uint {
	t.Helper()
	w, out := doReq(r, http.MethodPost, "/api/worklog/projects", 1, map[string]interface{}{
		"name": "拍照考勤测试工地", "day_price_cents": 32000,
	})
	data := mustOK(t, w, out, "创建工地")
	return uint(data["id"].(float64))
}

func TestValidPhotoSlot(t *testing.T) {
	for _, s := range []string{PhotoSlotMorning, PhotoSlotAfternoon, PhotoSlotCustom, "custom_3", "custom_10"} {
		if !validPhotoSlot(s) {
			t.Fatalf("应允许场次 %s", s)
		}
	}
	for _, s := range []string{"", "custom_", "custom_2", "custom_x", "morning;drop"} {
		if validPhotoSlot(s) {
			t.Fatalf("不应允许场次 %s", s)
		}
	}
}

func TestDedupePhotoAttendanceSessionsMergesWorkers(t *testing.T) {
	r, db := setupTest(t)
	w1 := photoTestWorker(t, r, "迁移工人甲")
	w2 := photoTestWorker(t, r, "迁移工人乙")
	w3 := photoTestWorker(t, r, "迁移工人丙")
	s1 := PhotoAttendanceSession{UserID: 1, Date: "2026-12-20", Slot: PhotoSlotMorning, IdempotencyKey: "migrate-photo-1", WorkerIDs: fmt.Sprintf("[%d,%d]", w1, w2), Status: PhotoAttendanceConfirmed}
	s2 := PhotoAttendanceSession{UserID: 1, Date: "2026-12-20", Slot: PhotoSlotMorning, IdempotencyKey: "migrate-photo-2", WorkerIDs: fmt.Sprintf("[%d]", w3), Status: PhotoAttendanceConfirmed}
	if err := db.Create(&s1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&s2).Error; err != nil {
		t.Fatal(err)
	}
	for _, e := range []PhotoAttendanceEntry{
		{UserID: 1, SessionID: s1.ID, WorkerID: w1, Date: s1.Date, Slot: s1.Slot, Status: PhotoAttendanceConfirmed},
		{UserID: 1, SessionID: s1.ID, WorkerID: w2, Date: s1.Date, Slot: s1.Slot, Status: PhotoAttendanceConfirmed},
		{UserID: 1, SessionID: s2.ID, WorkerID: w3, Date: s2.Date, Slot: s2.Slot, Status: PhotoAttendanceConfirmed},
	} {
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := dedupePhotoAttendanceSessions(db); err != nil {
		t.Fatal(err)
	}
	var confirmed []PhotoAttendanceSession
	if err := db.Where("status = ?", PhotoAttendanceConfirmed).Find(&confirmed).Error; err != nil {
		t.Fatal(err)
	}
	if len(confirmed) != 1 {
		t.Fatalf("应只保留一个确认场次，实际 %d", len(confirmed))
	}
	var ids []uint
	if err := json.Unmarshal([]byte(confirmed[0].WorkerIDs), &ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 {
		t.Fatalf("保留场次应合并3名工人，实际 %v", ids)
	}
	var n int64
	db.Model(&PhotoAttendanceEntry{}).Where("session_id = ? AND status = ?", confirmed[0].ID, PhotoAttendanceConfirmed).Count(&n)
	if n != 3 {
		t.Fatalf("保留场次应有3条确认明细，实际 %d", n)
	}
	db.Model(&PhotoAttendanceEntry{}).Where("session_id = ? AND status = ?", s1.ID, PhotoAttendanceConfirmed).Count(&n)
	if n != 0 {
		t.Fatalf("被撤销场次不应再有确认明细，实际 %d", n)
	}
}

func TestPhotoAttendanceStableSlotSurvivesReorder(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "稳定场次工人")
	slots := []interface{}{
		map[string]interface{}{"id": "slot_a", "name": "早场A", "start_time": "07:00", "end_time": "09:00"},
		map[string]interface{}{"id": "slot_b", "name": "午场B", "start_time": "13:00", "end_time": "15:00"},
	}
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "稳定场次规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": slots, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	data := mustOK(t, w, out, "创建稳定场次规则")
	ruleID := uint(data["rule"].(map[string]interface{})["id"].(float64))
	photoConfirm(t, r, "stable-slot-1", "2026-12-22", "slot_a", 0, []uint{wid})
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/rules/%d", ruleID), 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "稳定场次规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{slots[1], slots[0]}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	mustOK(t, w, out, "重排场次")
	w, out = doReq(r, http.MethodGet, "/api/worklog/attendance/photo/sessions?date=2026-12-22", 1, nil)
	data = mustOK(t, w, out, "查询历史场次")
	sessions := data["sessions"].([]interface{})
	if len(sessions) != 1 || sessions[0].(map[string]interface{})["slot_label"] != "早场A" {
		t.Fatalf("历史场次名称不应随规则重排变化：%v", sessions)
	}
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/rules/%d", ruleID), 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "稳定场次规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{slots[1]}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("已有历史记录的场次 ID 不应被删除")
	}
}

func TestPhotoRuleStableIDsRejectLegacySlot(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "稳定ID兼容工人")
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "稳定ID规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{map[string]interface{}{"id": "slot_a", "name": "早场A", "start_time": "07:00", "end_time": "09:00"}}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	mustOK(t, w, out, "创建稳定ID规则")
	w, out = doReq(r, http.MethodPost, "/api/worklog/attendance/photo/confirm", 1, map[string]interface{}{
		"worker_ids": []int{int(wid)}, "date": "2026-12-24", "slot": PhotoSlotMorning, "idempotency_key": "stable-reject-legacy",
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("稳定 ID 规则不应通过下标回退接受旧场次")
	}
}

func TestPhotoAttendanceIdempotencyKeyRejectsDifferentPayload(t *testing.T) {
	r, db := setupTest(t)
	wid := photoTestWorker(t, r, "幂等冲突工人")
	photoConfirm(t, r, "same-key-different-date", "2026-12-25", PhotoSlotMorning, 0, []uint{wid})
	w, out := doReq(r, http.MethodPost, "/api/worklog/attendance/photo/confirm", 1, map[string]interface{}{
		"worker_ids": []int{int(wid)}, "date": "2026-12-26", "slot": PhotoSlotMorning, "idempotency_key": "same-key-different-date",
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("同一幂等键用于不同日期应返回冲突")
	}
	var n int64
	db.Model(&PhotoAttendanceSession{}).Where("idempotency_key = ?", "same-key-different-date").Count(&n)
	if n != 1 {
		t.Fatalf("应只保留首次场次，实际 %d", n)
	}
}

func TestPhotoAttendanceIdempotencyKeyScopedByUser(t *testing.T) {
	r, _ := setupTest(t)
	w1 := photoTestWorker(t, r, "用户一工人")
	photoConfirm(t, r, "shared-key-across-users", "2026-12-29", PhotoSlotMorning, 0, []uint{w1})
	w, out := doReq(r, http.MethodPost, "/api/worklog/workers", 2, map[string]interface{}{"name": "用户二工人", "daily_wage_cents": 30000})
	data := mustOK(t, w, out, "用户二创建工人")
	w2 := uint(data["id"].(float64))
	w, out = doReq(r, http.MethodPost, "/api/worklog/attendance/photo/confirm", 2, map[string]interface{}{
		"worker_ids": []int{int(w2)}, "date": "2026-12-29", "slot": PhotoSlotMorning, "idempotency_key": "shared-key-across-users",
	})
	mustOK(t, w, out, "不同用户可复用同一幂等键")
}
func photoConfirm(t *testing.T, r *gin.Engine, key, date, slot string, projectID uint, workerIDs []uint) map[string]interface{} {
	t.Helper()
	w, out := doReq(r, http.MethodPost, "/api/worklog/attendance/photo/confirm", 1, map[string]interface{}{
		"idempotency_key": key, "date": date, "slot": slot, "project_id": projectID, "worker_ids": workerIDs,
	})
	return mustOK(t, w, out, "确认拍照考勤")
}

func TestPhotoAttendanceConfirmAndStats(t *testing.T) {
	r, db := setupTest(t)
	w1 := photoTestWorker(t, r, "打卡甲")
	w2 := photoTestWorker(t, r, "打卡乙")
	pid := photoTestProject(t, r)

	res := photoConfirm(t, r, "photo-key-0001", "2026-12-06", PhotoSlotMorning, pid, []uint{w1, w2})
	session := res["session"].(map[string]interface{})
	if got := len(session["entries"].([]interface{})); got != 2 {
		t.Fatalf("场次应记录 2 人，实际 %d", got)
	}
	var payRecords int64
	db.Model(&WorkRecord{}).Where("worker_id IN ? AND date = ?", []uint{w1, w2}, "2026-12-06").Count(&payRecords)
	if payRecords != 0 {
		t.Fatalf("拍照考勤不应自动生成计酬记工，实际 %d 条", payRecords)
	}

	w, out := doReq(r, http.MethodGet, "/api/worklog/attendance/grid?start=2026-12-06&end=2026-12-06", 1, nil)
	data := mustOK(t, w, out, "考勤网格")
	rows := data["workers"].([]interface{})
	if len(rows) != 2 {
		t.Fatalf("考勤网格应有 2 人，实际 %d", len(rows))
	}
	for _, item := range rows {
		row := item.(map[string]interface{})
		totals := row["totals"].(map[string]interface{})
		if totals["attend_days"].(float64) != 1 || totals["days"].(float64) != 1 {
			t.Fatalf("拍照考勤应计 1 个出勤日：%v", totals)
		}
		if totals["amount_cents"].(float64) != 0 || totals["photo_checkin_days"].(float64) != 1 {
			t.Fatalf("拍照考勤不应计工钱：%v", totals)
		}
	}

	w, out = doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/attendance?worker_id=%d&year=2026&month=12", w1), 1, nil)
	data = mustOK(t, w, out, "月度考勤")
	if data["days"].(float64) != 1 {
		t.Fatalf("月度考勤天数应为 1，实际 %v", data["days"])
	}
	cells := data["cells"].([]interface{})
	if len(cells) != 1 || cells[0].(map[string]interface{})["photo_checkin"] != true {
		t.Fatalf("月度考勤应标记拍照打卡：%v", cells)
	}
}

func TestPhotoAttendanceIdempotentAndRevoke(t *testing.T) {
	r, _ := setupTest(t)
	w1 := photoTestWorker(t, r, "打卡丙")
	pid := photoTestProject(t, r)

	first := photoConfirm(t, r, "photo-key-0002", "2026-12-07", PhotoSlotMorning, pid, []uint{w1})
	if first["duplicate"] != false {
		t.Fatalf("首次确认不应标记重复：%v", first)
	}
	second := photoConfirm(t, r, "photo-key-0002", "2026-12-07", PhotoSlotMorning, pid, []uint{w1})
	if second["duplicate"] != true {
		t.Fatalf("同幂等键重试应返回首次结果：%v", second)
	}
	photoConfirm(t, r, "photo-key-0003", "2026-12-07", PhotoSlotAfternoon, pid, []uint{w1})

	w, out := doReq(r, http.MethodGet, "/api/worklog/attendance/grid?start=2026-12-07&end=2026-12-07", 1, nil)
	data := mustOK(t, w, out, "早晚打卡网格")
	row := data["workers"].([]interface{})[0].(map[string]interface{})
	if row["totals"].(map[string]interface{})["days"].(float64) != 1 {
		t.Fatalf("早晚打卡同一天只能计 1 天：%v", row)
	}
	cell := row["cells"].([]interface{})[0].(map[string]interface{})
	if got := len(cell["checkin_slots"].([]interface{})); got != 2 {
		t.Fatalf("应保留早晚两个场次，实际 %d", got)
	}

	sessionID := uint(first["session"].(map[string]interface{})["id"].(float64))
	w, out = doReq(r, http.MethodPost, fmt.Sprintf("/api/worklog/attendance/photo/sessions/%d/revoke", sessionID), 1, nil)
	mustOK(t, w, out, "撤回早场")
	w, out = doReq(r, http.MethodGet, "/api/worklog/attendance/grid?start=2026-12-07&end=2026-12-07", 1, nil)
	data = mustOK(t, w, out, "撤回后网格")
	row = data["workers"].([]interface{})[0].(map[string]interface{})
	cell = row["cells"].([]interface{})[0].(map[string]interface{})
	if got := len(cell["checkin_slots"].([]interface{})); got != 1 {
		t.Fatalf("撤回早场后应只剩午场，实际 %d", got)
	}
}
