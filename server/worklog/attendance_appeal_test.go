package worklog

import (
	"fmt"
	"net/http"
	"testing"
)

func TestAttendanceAppealFlow(t *testing.T) {
	r, db := setupTest(t)
	wid := photoTestWorker(t, r, "申诉工人")
	w, out := doReq(r, http.MethodPost, "/api/worklog/attendance/appeals", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-21", "category": "漏记考勤", "content": "当天上午在场，但考勤未记录",
	})
	data := mustOK(t, w, out, "提交考勤申诉")
	id := uint(data["appeal"].(map[string]interface{})["id"].(float64))
	if data["appeal"].(map[string]interface{})["status"] != AttendanceAppealPending {
		t.Fatal("新申诉应为待审核")
	}
	w, out = doReq(r, http.MethodGet, "/api/worklog/attendance/appeals?status=pending", 1, nil)
	data = mustOK(t, w, out, "查询待审核申诉")
	if len(data["appeals"].([]interface{})) != 1 {
		t.Fatal("待审核申诉数量不对")
	}
	w, out = doReq(r, http.MethodPost, fmt.Sprintf("/api/worklog/attendance/appeals/%d/review", id), 1, map[string]interface{}{"action": "approve", "note": "已人工补记"})
	data = mustOK(t, w, out, "通过考勤申诉")
	if data["appeal"].(map[string]interface{})["status"] != AttendanceAppealApproved {
		t.Fatal("申诉状态未更新")
	}
	w, out = doReq(r, http.MethodPost, fmt.Sprintf("/api/worklog/attendance/appeals/%d/review", id), 1, map[string]interface{}{"action": "reject", "note": "重复审核"})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("已处理申诉不应被再次审核覆盖")
	}
	var n int64
	db.Model(&WorkRecord{}).Where("worker_id = ?", wid).Count(&n)
	if n != 0 {
		t.Fatal("申诉审核不应自动生成工资记录")
	}
}
