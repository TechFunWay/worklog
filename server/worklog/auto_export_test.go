package worklog

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"smallgo/server/database"
	"smallgo/server/sysconfig"
)

// TestFSSandbox 目录浏览只在允许根内，越界一律拒绝（防路径穿越）。
func TestFSSandbox(t *testing.T) {
	r, db := setupTest(t)
	root := t.TempDir()
	if err := db.Create(&database.User{ID: 1, Username: "admin", Password: "x", Role: "admin", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, allowedRootsKey, root, 0); err != nil {
		t.Fatal(err)
	}

	// 系统管理员可看根列表。
	w, out := doReq(r, http.MethodGet, "/api/worklog/fs/list", 1, nil)
	data := mustOK(t, w, out, "fs roots")
	roots, _ := data["roots"].([]interface{})
	if len(roots) != 1 || roots[0].(string) != root {
		t.Fatalf("允许根目录错误: %v", roots)
	}

	// 越界：/etc 不在允许根内。
	if w, out := doReq(r, http.MethodGet, "/api/worklog/fs/list?path=/etc", 1, nil); w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("/etc 不该可浏览")
	}
	// 穿越：root/../../etc。
	if w, out := doReq(r, http.MethodGet, "/api/worklog/fs/list?path="+root+"/../../../../etc", 1, nil); w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal(".. 穿越不该成功")
	}
	// 合法：在根下建子目录再列出来。
	if w, out := doReq(r, http.MethodPost, "/api/worklog/fs/mkdir", 1, map[string]interface{}{"path": root, "name": "工资表"}); out["code"].(float64) != 0 {
		t.Fatalf("建目录失败: %s", w.Body.String())
	}
	w2, out2 := doReq(r, http.MethodGet, "/api/worklog/fs/list?path="+url.QueryEscape(root), 1, nil)
	d2 := mustOK(t, w2, out2, "list root")
	found := false
	for _, d := range d2["dirs"].([]interface{}) {
		if d.(map[string]interface{})["name"] == "工资表" {
			found = true
		}
	}
	if !found {
		t.Fatal("新建目录没出现在列表里")
	}

	// 业务老板/组长但不是系统管理员：一律 403。
	if err := db.Create(&database.User{ID: 2, Username: "boss", Password: "x", Role: "user", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if w, out := doReq(r, http.MethodGet, "/api/worklog/fs/list", 2, nil); w.Code != http.StatusForbidden || out["code"].(float64) == 0 {
		t.Fatalf("普通用户不该能浏览系统目录: %d %s", w.Code, w.Body.String())
	}
	bindLeader(t, db, 61)
	if w, out := doReq(r, http.MethodGet, "/api/worklog/fs/list", 61, nil); w.Code != http.StatusForbidden || out["code"].(float64) == 0 {
		t.Fatalf("组长不该能浏览系统目录: %d %s", w.Code, w.Body.String())
	}
}

// TestFSSandboxRejectsSymlinkEscape 对不存在目标也要解析最近存在祖先的 symlink。
func TestFSSandboxRejectsSymlinkEscape(t *testing.T) {
	r, db := setupTest(t)
	root := t.TempDir()
	outside := t.TempDir()
	if err := db.Create(&database.User{ID: 1, Username: "admin", Password: "x", Role: "admin", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, allowedRootsKey, root, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink 不可用: %v", err)
	}

	// link/newdir 本身不存在，但 link 已指向允许根外，必须拒绝。
	escape := filepath.Join(root, "link", "newdir")
	if w, out := doReq(r, http.MethodGet, "/api/worklog/fs/list?path="+url.QueryEscape(escape), 1, nil); w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("symlink 祖先逃逸不该成功")
	}
	if w, out := doReq(r, http.MethodPost, "/api/worklog/fs/mkdir", 1, map[string]interface{}{"path": escape, "name": "x"}); w.Code == http.StatusOK && out["code"].(float64) == 0 {
		t.Fatal("通过 symlink 祖先建目录不该成功")
	}
}

// TestAutoExportRun 手动触发定时导出的那次生成（考勤 + 结算两种）。
func TestAutoExportRun(t *testing.T) {
	r, db := setupTest(t)
	wk := v06Worker(t, r, "张三", 30000, 0)
	v06Record(t, r, 1, map[string]interface{}{"worker_id": wk, "date": "2026-11-02", "type": "day", "quantity": "1"})
	v06Settle(t, r, map[string]interface{}{"worker_id": wk})

	w, out := doReq(r, http.MethodPost, "/api/worklog/auto-export/run?scope=both", 1, nil)
	data := mustOK(t, w, out, "auto export run")
	files, _ := data["files"].([]interface{})
	if len(files) != 2 {
		t.Fatalf("both 应生成 2 个文件，实际 %d: %v", len(files), files)
	}
	for _, f := range files {
		p := f.(string)
		if !strings.Contains(p, "auto") {
			t.Fatalf("文件应落在 auto 子目录: %s", p)
		}
		st, err := os.Stat(p)
		if err != nil || st.Size() == 0 {
			t.Fatalf("文件未生成: %s %v", p, err)
		}
	}
	// 结算那份应该是合法的 xlsx（zip 头 PK）
	for _, f := range files {
		p := f.(string)
		if strings.Contains(p, "结算") {
			b, _ := os.ReadFile(p)
			if len(b) < 4 || string(b[:2]) != "PK" {
				t.Fatal("结算 Excel 不是合法 xlsx")
			}
		}
	}
	_ = filepath.Dir(files[0].(string))
	_ = db
}

// TestAutoExportScope 只导考勤时不出结算文件。
func TestAutoExportScope(t *testing.T) {
	r, _ := setupTest(t)
	wk := v06Worker(t, r, "李四", 30000, 0)
	v06Record(t, r, 1, map[string]interface{}{"worker_id": wk, "date": "2026-11-03", "type": "day", "quantity": "1"})
	w, out := doReq(r, http.MethodPost, "/api/worklog/auto-export/run?scope=attendance", 1, nil)
	data := mustOK(t, w, out, "auto export attendance")
	files := data["files"].([]interface{})
	if len(files) != 1 || !strings.Contains(files[0].(string), "考勤") {
		t.Fatalf("只导考勤应为 1 个考勤文件: %v", files)
	}
}

// TestPruneAutoExportsOnlyCurrentUser 一个用户触发清理不能删除其他用户的旧文件。
func TestPruneAutoExportsOnlyCurrentUser(t *testing.T) {
	_, db := setupTest(t)
	if err := db.Create(&[]database.User{
		{ID: 1, Username: "alice", Password: "x", Role: "user", Status: 1},
		{ID: 2, Username: "bob", Password: "x", Role: "user", Status: 1},
	}).Error; err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	now := time.Now()
	old := now.AddDate(0, 0, -40)
	aliceFile := filepath.Join(base, "auto", now.Format("2006-01"), "1-alice", "old.xlsx")
	bobFile := filepath.Join(base, "auto", now.Format("2006-01"), "2-bob", "old.xlsx")
	for _, p := range []string{aliceFile, bobFile} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}

	pruneAutoExports(db, 1, base, now)
	if _, err := os.Stat(aliceFile); !os.IsNotExist(err) {
		t.Fatalf("当前用户的过期文件未清理: %v", err)
	}
	if _, err := os.Stat(bobFile); err != nil {
		t.Fatalf("其他用户的文件被误删: %v", err)
	}
}

// TestAutoExportFilesPrivateUniqueAndSerialized 同一分钟并发导出必须互斥、唯一且 0600。
func TestAutoExportFilesPrivateUniqueAndSerialized(t *testing.T) {
	_, db := setupTest(t)
	dir := t.TempDir()
	if err := sysconfig.UpdateConfig(db, exportDirConfigKey, dir, 0); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 27, 20, 0, 0, 0, time.Local)
	const n = 4
	paths := make(chan string, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			files, err := exportForUser(db, 1, "attendance", now)
			if err != nil {
				errs <- err
				return
			}
			for _, p := range files {
				paths <- p
			}
		}()
	}
	wg.Wait()
	close(paths)
	close(errs)
	for err := range errs {
		t.Fatalf("并发自动导出失败: %v", err)
	}
	unique := map[string]struct{}{}
	for p := range paths {
		unique[p] = struct{}{}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("导出文件不存在: %s %v", p, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("导出文件权限 = %o, want 600", info.Mode().Perm())
		}
		if info.Size() == 0 {
			t.Fatalf("导出文件为空: %s", p)
		}
	}
	if len(unique) != n {
		t.Fatalf("同一分钟生成 %d 个文件，want %d 个唯一文件", len(unique), n)
	}
}

// TestAutoExportTickCatchesUpAndPersistsSuccess 错过计划分钟后启动/下一次 tick 补跑，
// 成功后持久化 last_success，后续 tick 不重复。
func TestAutoExportTickCatchesUpAndPersistsSuccess(t *testing.T) {
	_, db := setupTest(t)
	if err := db.Create(&database.User{ID: 1, Username: "boss", Password: "x", Role: "user", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := sysconfig.UpdateConfig(db, exportDirConfigKey, dir, 0); err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportEnabled, "true", 1); err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportTimeKey, "00:00", 1); err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportScopeKey, "attendance", 1); err != nil {
		t.Fatal(err)
	}

	runAutoExportTick()
	lastRaw, err := sysconfig.GetConfig(db, autoExportLastSuccessKey, 1)
	if err != nil || lastRaw == "" {
		t.Fatalf("成功后未持久化 last_success: %q %v", lastRaw, err)
	}
	last, err := time.Parse(time.RFC3339, lastRaw)
	if err != nil || !sameLocalDate(last, time.Now()) {
		t.Fatalf("last_success 时间不正确: %q %v", lastRaw, err)
	}
	if got := countAutoExportFiles(t, dir); got != 1 {
		t.Fatalf("补跑生成文件数 = %d, want 1", got)
	}

	// 同一计划周期再次 tick 不应重复导出。
	runAutoExportTick()
	if got := countAutoExportFiles(t, dir); got != 1 {
		t.Fatalf("成功后重复导出，文件数 = %d", got)
	}
}

// TestAutoExportTickFailureBackoffThenRetry 失败不标记成功，写 next_retry 退避；
// 到重试时间且目录恢复后可以成功并清退避状态。
func TestAutoExportTickFailureBackoffThenRetry(t *testing.T) {
	_, db := setupTest(t)
	if err := db.Create(&database.User{ID: 1, Username: "boss", Password: "x", Role: "user", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportEnabled, "true", 1); err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportTimeKey, "00:00", 1); err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportScopeKey, "attendance", 1); err != nil {
		t.Fatal(err)
	}
	// 相对路径会让 resolveExportDir 失败。
	if err := sysconfig.UpdateConfig(db, exportDirConfigKey, "relative/dir", 0); err != nil {
		t.Fatal(err)
	}

	runAutoExportTick()
	if last, err := sysconfig.GetConfig(db, autoExportLastSuccessKey, 1); err == nil && last != "" {
		t.Fatalf("失败后不应标记 last_success: %q", last)
	}
	nextRaw, err := sysconfig.GetConfig(db, autoExportNextRetryKey, 1)
	if err != nil || nextRaw == "" {
		t.Fatalf("失败后未写 next_retry: %q %v", nextRaw, err)
	}
	next, err := time.Parse(time.RFC3339, nextRaw)
	if err != nil || !next.After(time.Now()) {
		t.Fatalf("next_retry 应在未来: %q %v", nextRaw, err)
	}
	if got := autoExportFailureCount(db, 1); got != 1 {
		t.Fatalf("失败计数 = %d, want 1", got)
	}

	// 恢复目录并把退避时间设为已到，模拟下一次重试。
	dir := t.TempDir()
	if err := sysconfig.UpdateConfig(db, exportDirConfigKey, dir, 0); err != nil {
		t.Fatal(err)
	}
	if err := sysconfig.UpdateConfig(db, autoExportNextRetryKey, time.Now().Add(-time.Second).Format(time.RFC3339), 1); err != nil {
		t.Fatal(err)
	}
	runAutoExportTick()
	if last, err := sysconfig.GetConfig(db, autoExportLastSuccessKey, 1); err != nil || last == "" {
		t.Fatalf("重试成功后未写 last_success: %q %v", last, err)
	}
	if next, err := sysconfig.GetConfig(db, autoExportNextRetryKey, 1); err != nil || next != "" {
		t.Fatalf("成功后未清 next_retry: %q %v", next, err)
	}
	if got := autoExportFailureCount(db, 1); got != 0 {
		t.Fatalf("成功后失败计数 = %d, want 0", got)
	}
	if got := countAutoExportFiles(t, dir); got != 1 {
		t.Fatalf("重试成功文件数 = %d, want 1", got)
	}
}

func countAutoExportFiles(t *testing.T, root string) int {
	t.Helper()
	count := 0
	if err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(info.Name(), ".xlsx") {
			count++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return count
}
