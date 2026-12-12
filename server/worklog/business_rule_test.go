package worklog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"smallgo/server/database"
)

func TestPhotoRuleRejectsDuplicateSlotIDs(t *testing.T) {
	r, _ := setupTest(t)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "重复场次", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{
			map[string]interface{}{"id": "slot_same", "name": "早场", "start_time": "07:00", "end_time": "09:00"},
			map[string]interface{}{"id": "slot_same", "name": "午场", "start_time": "13:00", "end_time": "15:00"},
		}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("重复场次 ID 应被拒绝")
	}
}

func TestBusinessRuleExpectedVersionRejectsStaleEdit(t *testing.T) {
	r, _ := setupTest(t)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypeShiftConversion, "name": "版本规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"hours_per_day": "8", "rounding_mode": "ceil"},
	})
	data := mustOK(t, w, out, "创建版本规则")
	id := uint(data["rule"].(map[string]interface{})["id"].(float64))
	payload := map[string]interface{}{
		"rule_type": RuleTypeShiftConversion, "name": "版本规则 v2", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true, "expected_version": 1,
		"params": map[string]interface{}{"hours_per_day": "8", "rounding_mode": "ceil"},
	}
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/rules/%d", id), 1, payload)
	mustOK(t, w, out, "首次按预期版本更新")
	payload["name"] = "陈旧页面覆盖"
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/rules/%d", id), 1, payload)
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("陈旧 expected_version 应返回冲突")
	}
}

func TestMigratePhotoRuleSlotIDs(t *testing.T) {
	_, db := setupTest(t)
	rule := BusinessRule{UserID: 1, RuleType: RuleTypePhotoAttendance, Name: "旧拍照规则", ScopeType: RuleScopeGlobal, Enabled: true, Version: 1, ParamsJSON: `{"slots":[{"name":"早场","start_time":"07:00","end_time":"09:00"},{"name":"午场","start_time":"13:00","end_time":"15:00"}],"high_confidence_distance":0.45,"review_distance":0.6}`}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	if err := migratePhotoRuleSlotIDs(db); err != nil {
		t.Fatal(err)
	}
	var got BusinessRule
	db.First(&got, rule.ID)
	if !strings.Contains(got.ParamsJSON, `"id":"morning"`) || !strings.Contains(got.ParamsJSON, `"id":"afternoon"`) {
		t.Fatalf("旧规则未补稳定场次 ID: %s", got.ParamsJSON)
	}
	foundMarker := false
	for _, u := range database.Upgrades {
		if u.Version == "0.7.16" {
			foundMarker = true
		}
	}
	if !foundMarker {
		t.Fatal("缺少 0.7.16 降级保护标记")
	}
}
func TestBusinessRuleJSONIncludesParams(t *testing.T) {
	br := BusinessRule{RuleType: RuleTypeShiftConversion, Name: "序列化", ParamsJSON: `{"hours_per_day":"8"}`}
	b, err := json.Marshal(br)
	if err != nil || !strings.Contains(string(b), `"params"`) || !strings.Contains(string(b), `"hours_per_day"`) {
		t.Fatalf("规则 JSON 缺少 params：%s %v", b, err)
	}
}
func TestBusinessRuleAcceptsNumericShiftParams(t *testing.T) {
	r, _ := setupTest(t)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypeShiftConversion, "name": "数字参数规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"hours_per_day": 8, "overtime_hours_per_day": 4, "rounding_mode": "ceil"},
	})
	data := mustOK(t, w, out, "创建数字参数规则")
	rule := data["rule"].(map[string]interface{})
	params := rule["params"].(map[string]interface{})
	if params["hours_per_day"] != "8" || params["overtime_hours_per_day"] != "4" {
		t.Fatalf("数字参数未规范化为字符串：%v", params)
	}
}
func TestBusinessRuleShiftSyncAndSnapshot(t *testing.T) {
	r, db := setupTest(t)
	wid := photoTestWorker(t, r, "规则快照工人")
	ruleID := mustCreateRule(t, r, map[string]interface{}{"name": "规则班次", "hours_per_day": "8", "overtime_hours_per_day": "4", "rounding_mode": "ceil"})
	var br BusinessRule
	if err := db.Where("user_id = ? AND source_shift_rule_id = ?", 1, ruleID).First(&br).Error; err != nil {
		t.Fatalf("旧班次接口应同步 business_rules：%v", err)
	}
	w, out := doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "date": "2026-12-13", "type": TypeHour2DaySplit, "normal_hours": "8", "overtime_hours": "4", "shift_rule_id": ruleID, "unit_price_cents": 30000,
	})
	data := mustOK(t, w, out, "规则快照记工")
	if data["rule_id"].(float64) != float64(br.ID) || data["rule_version"].(float64) != float64(br.Version) || !strings.Contains(data["rule_snapshot"].(string), "shift_conversion") {
		t.Fatalf("记工规则快照不正确：%v", data)
	}
	before := br.Version
	w, out = doReq(r, http.MethodPut, fmt.Sprintf("/api/worklog/shift-rules/%d", ruleID), 1, map[string]interface{}{"name": "规则班次", "hours_per_day": "6", "rounding_mode": "ceil"})
	mustOK(t, w, out, "旧接口更新班次")
	if err := db.Where("id = ?", br.ID).First(&br).Error; err != nil {
		t.Fatal(err)
	}
	if br.Version <= before || !strings.Contains(br.ParamsJSON, "6") {
		t.Fatalf("旧接口更新未同步规则中心：%+v", br)
	}
}

func TestShiftRuleResolutionUsesScopeAndPriority(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "作用域工时工人")
	pid := photoTestProject(t, r)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypeShiftConversion, "name": "工地班次", "scope_type": RuleScopeProject, "scope_id": pid, "priority": 10, "enabled": true,
		"params": map[string]interface{}{"hours_per_day": "6", "rounding_mode": "ceil"},
	})
	data := mustOK(t, w, out, "创建工地班次规则")
	projectRuleID := uint(data["rule"].(map[string]interface{})["id"].(float64))
	w, out = doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "project_id": pid, "date": "2026-12-15", "type": TypeHour2DaySplit, "normal_hours": "6", "overtime_hours": "0", "rule_id": projectRuleID, "unit_price_cents": 30000,
	})
	data = mustOK(t, w, out, "按工地规则记工")
	if data["total_days"].(float64) != 1 || data["rule_id"].(float64) != float64(projectRuleID) {
		t.Fatalf("工地规则未覆盖全局规则：%v", data)
	}
}

func TestShiftRuleDoesNotCrossShiftFallback(t *testing.T) {
	r, _ := setupTest(t)
	wid := photoTestWorker(t, r, "班次隔离工人")
	pid := photoTestProject(t, r)
	globalID := mustCreateRule(t, r, map[string]interface{}{"name": "全局八小时", "hours_per_day": "8", "rounding_mode": "ceil"})
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypeShiftConversion, "name": "工地六小时", "scope_type": RuleScopeProject, "scope_id": pid, "priority": 10, "enabled": true,
		"params": map[string]interface{}{"hours_per_day": "6", "rounding_mode": "ceil"},
	})
	mustOK(t, w, out, "创建工地六小时规则")
	w, out = doReq(r, http.MethodPost, "/api/worklog/records", 1, map[string]interface{}{
		"worker_id": wid, "project_id": pid, "date": "2026-12-15", "type": TypeHour2DaySplit, "normal_hours": "6", "overtime_hours": "0", "shift_rule_id": globalID, "unit_price_cents": 30000,
	})
	data := mustOK(t, w, out, "按所选班次记工")
	if data["normal_hours_per_day"] != "8" || data["shift_rule_name"] != "全局八小时" {
		t.Fatalf("所选班次被其它班次规则覆盖：%v", data)
	}
}
func TestBusinessRuleScopeResolution(t *testing.T) {
	r, db := setupTest(t)
	makeRule := func(name, scope string, scopeID *uint, priority int) uint {
		w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
			"rule_type": RuleTypeShiftConversion, "name": name, "scope_type": scope, "scope_id": scopeID, "priority": priority, "enabled": true,
			"params": map[string]interface{}{"hours_per_day": "8", "rounding_mode": "ceil"},
		})
		data := mustOK(t, w, out, "创建拍照规则")
		return uint(data["rule"].(map[string]interface{})["id"].(float64))
	}
	global := makeRule("全局", RuleScopeGlobal, nil, 0)
	pid := photoTestProject(t, r)
	project := makeRule("工地", RuleScopeProject, &pid, 10)
	resolve := func(p, w *uint) uint {
		rr, err := resolveBusinessRule(db, 1, nil, RuleTypeShiftConversion, p, w, "2026-12-13")
		if err != nil || rr == nil {
			t.Fatalf("解析规则失败：%v %v", rr, err)
		}
		return rr.ID
	}
	if resolve(&pid, nil) != project || resolve(nil, nil) != global {
		t.Fatal("规则作用域优先级解析不正确")
	}
}

func TestPhotoAttendanceRuleSnapshot(t *testing.T) {
	r, db := setupTest(t)
	wid := photoTestWorker(t, r, "拍照规则工人")
	pid := photoTestProject(t, r)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "拍照快照规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{map[string]interface{}{"name": "早场", "start_time": "07:00", "end_time": "09:00"}}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	data := mustOK(t, w, out, "创建拍照规则")
	ruleID := uint(data["rule"].(map[string]interface{})["id"].(float64))
	w, out = doReq(r, http.MethodPost, "/api/worklog/attendance/photo/confirm", 1, map[string]interface{}{
		"worker_ids": []int{int(wid)}, "project_id": pid, "date": "2026-12-14", "slot": "morning", "idempotency_key": "rule-photo-1",
	})
	mustOK(t, w, out, "确认拍照考勤")
	var session PhotoAttendanceSession
	if err := db.Where("user_id = ? AND idempotency_key = ?", 1, "rule-photo-1").First(&session).Error; err != nil {
		t.Fatal(err)
	}
	if session.RuleID == nil || *session.RuleID != ruleID || !strings.Contains(session.RuleSnapshot, RuleTypePhotoAttendance) {
		t.Fatalf("拍照场次规则快照不正确：%+v", session)
	}
}

func TestPhotoAttendanceWorkerScopeRejected(t *testing.T) {
	r, _ := setupTest(t)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "工人拍照规则", "scope_type": RuleScopeWorker, "scope_id": 1, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{map[string]interface{}{"name": "早场", "start_time": "07:00", "end_time": "09:00"}}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	if w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("拍照考勤工人作用域应被拒绝")
	}
}
func TestBusinessRuleAudit(t *testing.T) {
	r, _ := setupTest(t)
	w, out := doReq(r, http.MethodPost, "/api/worklog/rules", 1, map[string]interface{}{
		"rule_type": RuleTypePhotoAttendance, "name": "审计规则", "scope_type": RuleScopeGlobal, "priority": 0, "enabled": true,
		"params": map[string]interface{}{"slots": []interface{}{map[string]interface{}{"name": "早场", "start_time": "07:00", "end_time": "09:00"}}, "high_confidence_distance": 0.45, "review_distance": 0.6},
	})
	data := mustOK(t, w, out, "创建审计规则")
	id := data["rule"].(map[string]interface{})["id"].(float64)
	w, out = doReq(r, http.MethodGet, fmt.Sprintf("/api/worklog/rules/%d/audits", uint(id)), 1, nil)
	data = mustOK(t, w, out, "规则审计")
	if len(data["audits"].([]interface{})) == 0 {
		t.Fatal("规则创建应写审计")
	}
}
