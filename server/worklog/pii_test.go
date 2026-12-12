package worklog

// pii_test.go — 工人敏感信息（身份证 / 银行卡）的加密、脱敏、权限与导出。
//
// 这三个字段都是选填；填了就必须：落库加密、接口只给掩码、完整值只给老板、
// 工资表导出要显式请求。

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"smallgo/server/database"
	"smallgo/server/sysconfig"
)

func piiWorker(t *testing.T, r *gin.Engine, uid int, body map[string]interface{}) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	return doReq(r, http.MethodPost, "/api/worklog/workers", uid, body)
}

// TestWorkerPIICreateAndMask 创建带敏感信息的工人：库里是密文，接口只回掩码。
func TestWorkerPIICreateAndMask(t *testing.T) {
	r, db := setupTest(t)
	w, out := piiWorker(t, r, 1, map[string]interface{}{
		"name": "张三", "worker_no": "W01", "daily_wage_cents": 30000,
		"id_card": "110101199003078888", "bank_card": "6222021234567890123", "bank_name": "工商银行",
	})
	data := mustOK(t, w, out, "create worker with pii")
	if data["worker_no"] != "W01" {
		t.Fatalf("工号未保存: %v", data["worker_no"])
	}
	if data["id_card_masked"] != "110101********8888" {
		t.Fatalf("身份证掩码错误: %v", data["id_card_masked"])
	}
	if data["bank_card_masked"] != "**** **** **** 0123" {
		t.Fatalf("银行卡掩码错误: %v", data["bank_card_masked"])
	}
	if data["id_card_set"] != true || data["bank_card_set"] != true {
		t.Fatal("已填标记未置位")
	}
	// 响应里绝不能出现明文
	if strings.Contains(w.Body.String(), "110101199003078888") || strings.Contains(w.Body.String(), "6222021234567890123") {
		t.Fatal("响应里泄露了明文敏感信息")
	}
	// 库里必须是密文
	var row Worker
	db.First(&row)
	if row.IDCardEnc == "" || row.BankCardEnc == "" {
		t.Fatal("敏感信息未加密落库")
	}
	if strings.Contains(row.IDCardEnc, "110101199003078888") || strings.Contains(row.BankCardEnc, "6222021234567890123") {
		t.Fatal("库里存的是明文")
	}
	// 解密应还原
	if p, err := piiDecrypt(db, row.BankCardEnc); err != nil || p != "6222021234567890123" {
		t.Fatalf("解密失败: %v %v", p, err)
	}
}

// TestWorkerPIIValidation 格式校验（选填，但填了要合法）。
func TestWorkerPIIValidation(t *testing.T) {
	r, _ := setupTest(t)
	if w, out := piiWorker(t, r, 1, map[string]interface{}{"name": "李四", "bank_card": "123"}); w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("过短银行卡号应被拒绝")
	}
	if w, out := piiWorker(t, r, 1, map[string]interface{}{"name": "李四", "id_card": "12345"}); w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("非法身份证号应被拒绝")
	}
	// 不填也能建
	if w, out := piiWorker(t, r, 1, map[string]interface{}{"name": "王五"}); out["code"].(float64) != 0 {
		t.Fatalf("不填敏感信息应能创建: %s", w.Body.String())
	}
}

// TestWorkerPIIPermission 完整值只给老板；组长/员工一律 403。
func TestWorkerPIIPermission(t *testing.T) {
	r, db := setupTest(t)
	w, out := piiWorker(t, r, 1, map[string]interface{}{
		"name": "赵六", "id_card": "110101199003078888", "bank_card": "6222021234567890123",
	})
	wid := uint(mustOK(t, w, out, "create")["id"].(float64))

	// 老板能看明文
	w2, out2 := doReq(r, http.MethodGet, "/api/worklog/workers/"+itoa(int(wid))+"/pii", 1, nil)
	pii := mustOK(t, w2, out2, "boss read pii")
	if pii["id_card"] != "110101199003078888" || pii["bank_card"] != "6222021234567890123" {
		t.Fatalf("老板应能看到明文: %v", pii)
	}

	// 组长 403
	bindLeader(t, db, 31)
	if w3, out3 := doReq(r, http.MethodGet, "/api/worklog/workers/"+itoa(int(wid))+"/pii", 31, nil); w3.Code == http.StatusOK && out3["code"].(float64) == 0 {
		t.Fatalf("组长不该看到明文: %v", out3)
	}

	// 员工 403
	bindEmployee(t, db, wid, 32)
	if w4, out4 := doReq(r, http.MethodGet, "/api/worklog/workers/"+itoa(int(wid))+"/pii", 32, nil); w4.Code == http.StatusOK && out4["code"].(float64) == 0 {
		t.Fatalf("员工不该看到明文: %v", out4)
	}
}

// TestPayrollExportWithPII 工资表导出：显式 with_pii=1 才带明文卡号，且仅老板。
func TestPayrollExportWithPII(t *testing.T) {
	r, db := setupTest(t)
	w, out := piiWorker(t, r, 1, map[string]interface{}{
		"name": "钱七", "worker_no": "W09", "daily_wage_cents": 30000,
		"bank_card": "6222021234567890123", "bank_name": "建设银行",
	})
	wid := uint(mustOK(t, w, out, "create")["id"].(float64))
	v06Record(t, r, 1, map[string]interface{}{"worker_id": wid, "date": "2026-11-01", "type": "day", "quantity": "1"})
	v06Settle(t, r, map[string]interface{}{"worker_id": wid})

	// 普通导出：有工号与开户行，没有卡号明文
	res, _ := doReq(r, http.MethodGet, "/api/worklog/export/settlements.csv", 1, nil)
	body := res.Body.String()
	if !strings.Contains(body, "工号") || !strings.Contains(body, "W09") {
		t.Fatalf("普通导出应含工号: %s", body[:200])
	}
	if strings.Contains(body, "6222021234567890123") {
		t.Fatal("普通导出不应含银行卡明文")
	}

	// with_pii=1：老板可拿到明文
	res2, _ := doReq(r, http.MethodGet, "/api/worklog/export/settlements.csv?with_pii=1", 1, nil)
	body2 := res2.Body.String()
	if !strings.Contains(body2, "6222021234567890123") {
		t.Fatalf("工资表应含银行卡明文: %s", body2[:300])
	}
	var auditRow database.AuditLog
	if err := db.Where("action = ?", "payroll_export_pii").Order("id DESC").First(&auditRow).Error; err != nil {
		t.Fatalf("缺少代发导出审计: %v", err)
	}
	if auditRow.UserID != 1 || auditRow.TargetType != "user" || auditRow.TargetID != 1 {
		t.Fatalf("代发导出审计上下文不完整: %#v", auditRow)
	}
	if !strings.Contains(auditRow.Detail, "settlements=1") || !strings.Contains(auditRow.Detail, "fields=bank_card,id_card") {
		t.Fatalf("代发导出审计范围缺失: %q", auditRow.Detail)
	}
	if strings.Contains(auditRow.Detail, "6222021234567890123") {
		t.Fatal("代发导出审计明细泄露银行卡明文")
	}

	// 组长带 with_pii=1 也拿不到
	bindLeader(t, db, 41)
	res3, _ := doReq(r, http.MethodGet, "/api/worklog/export/settlements.csv?with_pii=1", 41, nil)
	if strings.Contains(res3.Body.String(), "6222021234567890123") {
		t.Fatal("组长不该能导出银行卡明文")
	}
}

// TestWorkerPIIUpdateByBossOnly 组长编辑工人不会清空敏感信息。
func TestWorkerPIIUpdateByBossOnly(t *testing.T) {
	r, db := setupTest(t)
	w, out := piiWorker(t, r, 1, map[string]interface{}{
		"name": "孙八", "bank_card": "6222021234567890123", "daily_wage_cents": 30000,
	})
	wid := uint(mustOK(t, w, out, "create")["id"].(float64))

	bindLeader(t, db, 51)
	// 组长没有档案写权限（使用指南：档案查看为主），改薪资必须 403。
	if w2, o := doReq(r, http.MethodPut, "/api/worklog/workers/"+itoa(int(wid)), 51, map[string]interface{}{
		"name": "孙八", "daily_wage_cents": 35000,
	}); w2.Code != http.StatusForbidden {
		t.Fatalf("组长改薪资应为 403，实际 %d %v", w2.Code, o)
	}
	// 老板改薪资（不带敏感字段）不应清空已存的银行卡。
	if _, o := doReq(r, http.MethodPut, "/api/worklog/workers/"+itoa(int(wid)), 1, map[string]interface{}{
		"name": "孙八", "daily_wage_cents": 35000,
	}); o["code"].(float64) != 0 {
		t.Fatalf("老板改薪资失败: %v", o)
	}
	var row Worker
	db.First(&row, wid)
	if row.BankCardEnc == "" {
		t.Fatal("老板编辑（不带敏感字段）不应清空银行卡")
	}
}

// TestGetPIIKeyConcurrentSingleWinner 并发首次初始化只能落库一个赢家密钥。
func TestGetPIIKeyConcurrentSingleWinner(t *testing.T) {
	_, db := setupTest(t)
	const workers = 24
	start := make(chan struct{})
	keys := make(chan string, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			key, err := getPIIKey(db)
			if err != nil {
				errs <- err
				return
			}
			keys <- base64.StdEncoding.EncodeToString(key)
		}()
	}
	close(start)
	wg.Wait()
	close(keys)
	close(errs)
	for err := range errs {
		t.Fatalf("并发初始化 PII 密钥失败: %v", err)
	}
	unique := map[string]struct{}{}
	for key := range keys {
		unique[key] = struct{}{}
	}
	if len(unique) != 1 {
		t.Fatalf("并发初始化产生 %d 个不同密钥，want 1", len(unique))
	}
	stored, err := sysconfig.GetConfig(db, piiKeyConfigKey, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := unique[stored]; !ok {
		t.Fatal("数据库密钥与调用方返回值不一致")
	}
}

// TestGetPIIKeyRejectsInvalidExisting 已存在的非空非法密钥必须报错且不被覆盖。
func TestGetPIIKeyRejectsInvalidExisting(t *testing.T) {
	_, db := setupTest(t)
	bad := base64.StdEncoding.EncodeToString([]byte("too-short"))
	if err := sysconfig.UpdateConfig(db, piiKeyConfigKey, bad, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := getPIIKey(db); err == nil {
		t.Fatal("非法非空 PII 密钥应直接报错")
	}
	stored, err := sysconfig.GetConfig(db, piiKeyConfigKey, 0)
	if err != nil {
		t.Fatal(err)
	}
	if stored != bad {
		t.Fatalf("非法密钥被静默替换: got %q want %q", stored, bad)
	}
}

// TestWorkerPIIUpdateOmittedPreservesExplicitEmptyClears 老板省略 PII 字段保留原值，
// 显式传空串才清空。
func TestWorkerPIIUpdateOmittedPreservesExplicitEmptyClears(t *testing.T) {
	r, db := setupTest(t)
	w, out := piiWorker(t, r, 1, map[string]interface{}{
		"name": "周九", "daily_wage_cents": 30000,
		"id_card": "110101199003078888", "bank_card": "6222021234567890123",
	})
	wid := uint(mustOK(t, w, out, "create")["id"].(float64))
	var before Worker
	if err := db.First(&before, wid).Error; err != nil {
		t.Fatal(err)
	}

	// 省略两个 PII 字段：只改工资，原密文必须保留。
	if w, out := doReq(r, http.MethodPut, "/api/worklog/workers/"+itoa(int(wid)), 1, map[string]interface{}{
		"name": "周九", "daily_wage_cents": 35000,
	}); out["code"].(float64) != 0 {
		t.Fatalf("老板更新工人失败: %s", w.Body.String())
	}
	var after Worker
	db.First(&after, wid)
	if after.IDCardEnc != before.IDCardEnc || after.BankCardEnc != before.BankCardEnc {
		t.Fatal("省略 PII 字段时清空了原值")
	}

	// 显式空串：按清空处理。
	if w, out := doReq(r, http.MethodPut, "/api/worklog/workers/"+itoa(int(wid)), 1, map[string]interface{}{
		"name": "周九", "daily_wage_cents": 35000, "id_card": "", "bank_card": "",
	}); out["code"].(float64) != 0 {
		t.Fatalf("老板清空 PII 失败: %s", w.Body.String())
	}
	db.First(&after, wid)
	if after.IDCardEnc != "" || after.BankCardEnc != "" {
		t.Fatal("显式空串未清空 PII")
	}
}

// TestPIIReadAuditContainsContextButNoPlaintext 明文读取必须留下操作者/目标/范围/IP，
// 且审计明细不能包含明文。
func TestPIIReadAuditContainsContextButNoPlaintext(t *testing.T) {
	r, db := setupTest(t)
	w, out := piiWorker(t, r, 1, map[string]interface{}{
		"name": "吴十", "daily_wage_cents": 30000,
		"id_card": "110101199003078888", "bank_card": "6222021234567890123",
	})
	wid := uint(mustOK(t, w, out, "create")["id"].(float64))

	req := httptest.NewRequest(http.MethodGet, "/api/worklog/workers/"+itoa(int(wid))+"/pii", nil)
	req.Header.Set("X-Test-User", "1")
	req.RemoteAddr = "203.0.113.9:1234"
	recorder := httptest.NewRecorder()
	r.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("读取 PII 失败: %d %s", recorder.Code, recorder.Body.String())
	}

	var row database.AuditLog
	if err := db.Where("action = ?", "worker_pii_read").Order("id DESC").First(&row).Error; err != nil {
		t.Fatalf("缺少 PII 读取审计: %v", err)
	}
	if row.UserID != 1 || row.TargetType != "worker" || row.TargetID != wid || row.IP != "203.0.113.9" {
		t.Fatalf("PII 审计上下文不完整: %#v", row)
	}
	if !strings.Contains(row.Detail, "fields=id_card,bank_card") || !strings.Contains(row.Detail, "owner_user_id=1") {
		t.Fatalf("PII 审计范围缺失: %q", row.Detail)
	}
	if strings.Contains(row.Detail, "110101199003078888") || strings.Contains(row.Detail, "6222021234567890123") {
		t.Fatal("PII 审计明细泄露明文")
	}
}
