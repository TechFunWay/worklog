package worklog

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"smallgo/server/database"
	"smallgo/server/version"

	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestValidateBackupDBRejectsForeignSmallgoDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "smallgo.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, password TEXT, role TEXT, status INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, username, password, role, status) VALUES (1, 'admin', 'hash', 'admin', 1)`); err != nil {
		t.Fatal(err)
	}

	if err := validateBackupDB(path); err == nil || !strings.Contains(err.Error(), "work_records") {
		t.Fatalf("foreign smallgo database error = %v, want missing work_records", err)
	}
}

func TestValidateBackupDBRejectsPost06BackupWithoutAmountColumn(t *testing.T) {
	withVersion(t, "v0.7.15")
	path := createBackup(t, false, true, "0.6.0")
	if err := validateBackupDB(path); err == nil || !strings.Contains(err.Error(), "amount_cents") {
		t.Fatalf("post-0.6 missing amount error = %v, want amount_cents", err)
	}
}

func TestValidateAndNormalizeV05BackupWithoutAmountColumn(t *testing.T) {
	withVersion(t, "v0.7.15")
	path := createBackup(t, false, true, "0.5.1")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO work_records (id, user_id, worker_id, date, type, quantity, unit_price_cents) VALUES (1, 1, 1, '2025-01-01', 'hour', '1.5', 101)`); err != nil {
		t.Fatal(err)
	}

	if err := validateBackupDB(path); err != nil {
		t.Fatalf("v0.5 backup rejected: %v", err)
	}
	if err := normalizeLegacyBackup(path); err != nil {
		t.Fatalf("normalize v0.5 backup: %v", err)
	}

	// AutoMigrate 添加 v0.6 的 wage/subsidy/deduct 列后，backfillV06 的旧版口径是：
	// amount = 数量 × 单价（四舍五入到分），wage = amount，补贴/扣款 = 0。
	gdb, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(gdb); err != nil {
		t.Fatalf("AutoMigrate v0.5 backup: %v", err)
	}
	if err := backfillV06(gdb); err != nil {
		t.Fatalf("backfill v0.5 backup: %v", err)
	}
	var got struct {
		Amount  int64
		Wage    int64
		Subsidy int64
		Deduct  int64
	}
	if err := gdb.Raw(`SELECT amount_cents AS amount, wage_cents AS wage, subsidy_cents AS subsidy, deduct_cents AS deduct FROM work_records WHERE id = 1`).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Amount != 152 || got.Wage != 152 || got.Subsidy != 0 || got.Deduct != 0 {
		t.Fatalf("v0.5 backfill = %+v, want amount/wage=152 subsidy/deduct=0", got)
	}
}

func TestValidateBackupDBAcceptsCurrentAndOlderVersions(t *testing.T) {
	withVersion(t, "v0.7.15")
	path := createValidBackup(t, true, "0.6.0", "0.7.14", "v0.7.15")
	if err := validateBackupDB(path); err != nil {
		t.Fatalf("current/older backup rejected: %v", err)
	}
}

func TestValidateBackupDBRejectsFutureVersionUsingNumericMaximum(t *testing.T) {
	withVersion(t, "v0.9.5")
	path := createValidBackup(t, true, "0.9.0", "0.10.0")
	if err := validateBackupDB(path); err == nil || !strings.Contains(err.Error(), "0.10.0") || !strings.Contains(err.Error(), "高于") {
		t.Fatalf("future backup error = %v, want numeric maximum 0.10.0 rejection", err)
	}
}

func TestValidateBackupDBAcceptsLegacyBackupWithoutUpgradeRecords(t *testing.T) {
	withVersion(t, "v0.7.15")
	path := createValidBackup(t, false)
	if err := validateBackupDB(path); err != nil {
		t.Fatalf("legacy backup rejected: %v", err)
	}
}

func TestValidateBackupDBAcceptsDevBuildVersion(t *testing.T) {
	withVersion(t, "dev")
	path := createValidBackup(t, true, "0.7.15")
	if err := validateBackupDB(path); err != nil {
		t.Fatalf("dev build rejected normal backup: %v", err)
	}
}

func TestCreatePreRestoreSnapshotUsesUniquePaths(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "current.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE sample (id INTEGER PRIMARY KEY, value TEXT)"); err != nil {
		t.Fatal(err)
	}

	first, err := createPreRestoreSnapshot(dbPath, db)
	if err != nil {
		t.Fatal(err)
	}
	second, err := createPreRestoreSnapshot(dbPath, db)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("snapshot paths collide: %s", first)
	}
	for _, path := range []string{first, second} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("snapshot %s not created: %v", path, err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("snapshot %s mode = %o, want 0600", path, info.Mode().Perm())
		}
	}
}

func TestReplaceFileFailureDoesNotTruncateOriginal(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "current.db")
	if err := os.WriteFile(dst, []byte("original-database"), 0644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "missing-source.db")
	if err := replaceFile(src, dst); err == nil {
		t.Fatal("replaceFile with missing source succeeded, want error")
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original-database" {
		t.Fatalf("original database changed after failed replace: %q", data)
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".current.db.restore-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("failed replace left temporary files: %v", matches)
	}
}

func TestReplaceFilePreservesDestinationPermissions(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "current.db")
	src := filepath.Join(dir, "restore.db")
	if err := os.WriteFile(dst, []byte("original"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("restored"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(src, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("destination mode = %o, want original 0640", info.Mode().Perm())
	}
}

func TestExecuteRestoreRollsBackAndRestartsOnReplaceFailure(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "current.db")
	stagePath := filepath.Join(dir, "stage.db")
	prePath := filepath.Join(dir, "current.db.pre-restore-test")
	for path, content := range map[string]string{
		dbPath:    "original",
		stagePath: "restored",
		prePath:   "snapshot",
	} {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	oldReplace, oldRestart, oldClose, oldRemove := restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars
	defer func() {
		restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars = oldReplace, oldRestart, oldClose, oldRemove
	}()

	var calls []string
	var events []string
	restoreRemoveSidecars = func(string) error {
		events = append(events, "sidecars")
		return nil
	}
	restoreReplaceFile = func(src, dst string) error {
		calls = append(calls, filepath.Base(src)+"->"+filepath.Base(dst))
		events = append(events, "replace:"+filepath.Base(src))
		if len(calls) == 1 {
			return errors.New("injected replace failure")
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0644)
	}
	restarted := false
	restoreRestartProcess = func() error {
		restarted = true
		events = append(events, "restart")
		return nil
	}
	restoreCloseDB = func(*sql.DB) error { return nil }

	result := executeRestore(dbPath, stagePath, prePath, nil, 42, "test-restore", nil)
	if result.ReplaceErr == nil {
		t.Fatal("ReplaceErr is nil, want injected failure")
	}
	if !result.RolledBack || result.RollbackErr != nil {
		t.Fatalf("rollback result = %+v, want success", result)
	}
	if !restarted || result.RestartErr != nil {
		t.Fatalf("restart result = %+v, restarted=%v", result, restarted)
	}
	if len(calls) != 2 || calls[0] != "stage.db->current.db" || calls[1] != "current.db.pre-restore-test->current.db" {
		t.Fatalf("replace calls = %v, want failed restore then snapshot rollback", calls)
	}
	wantEvents := []string{"sidecars", "replace:stage.db", "sidecars", "replace:current.db.pre-restore-test", "restart"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("restore events = %v, want %v", events, wantEvents)
	}
	data, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "snapshot" {
		t.Fatalf("database after rollback = %q, want snapshot", data)
	}
	if _, err := os.Stat(prePath); err != nil {
		t.Fatalf("rollback consumed the pre-restore snapshot: %v", err)
	}
}

func TestExecuteRestoreCloseFailureDoesNotRollbackButRestarts(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "current.db")
	if err := os.WriteFile(dbPath, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	oldReplace, oldRestart, oldClose, oldRemove := restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars
	defer func() {
		restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars = oldReplace, oldRestart, oldClose, oldRemove
	}()
	restoreCloseDB = func(*sql.DB) error { return errors.New("injected close failure") }
	restoreRemoveSidecars = func(string) error {
		t.Fatal("sidecars should not be removed after close failure")
		return nil
	}
	restoreReplaceFile = func(string, string) error {
		t.Fatal("main database must not be replaced after close failure")
		return nil
	}
	restarted := false
	restoreRestartProcess = func() error {
		restarted = true
		return nil
	}

	result := executeRestore(dbPath, "stage.db", "pre.db", nil, 1, "close-failure", nil)
	if result.CloseErr == nil || result.RollbackErr != nil || result.KeepGateClosed {
		t.Fatalf("close failure result = %+v", result)
	}
	if !restarted {
		t.Fatal("process was not restarted after close failure")
	}
	data, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("main database changed after close failure: %q", data)
	}
}

func TestExecuteRestoreSidecarFailureDoesNotReplaceOrRestart(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "current.db")
	if err := os.WriteFile(dbPath, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	oldReplace, oldRestart, oldClose, oldRemove := restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars
	defer func() {
		restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars = oldReplace, oldRestart, oldClose, oldRemove
	}()
	restoreCloseDB = func(*sql.DB) error { return nil }
	restoreRemoveSidecars = func(string) error { return errors.New("injected wal remove failure") }
	restoreReplaceFile = func(string, string) error {
		t.Fatal("database replaced after sidecar cleanup failure")
		return nil
	}
	restoreRestartProcess = func() error {
		t.Fatal("process restarted after sidecar cleanup failure")
		return nil
	}

	result := executeRestore(dbPath, "stage.db", "pre.db", nil, 1, "sidecar-failure", nil)
	if result.SidecarErr == nil || !result.KeepGateClosed || result.ReplaceErr != nil || result.RollbackErr != nil {
		t.Fatalf("sidecar failure result = %+v", result)
	}
	data, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("main database changed after sidecar failure: %q", data)
	}
}

func TestExecuteRestoreRollbackAbortsWhenSidecarCleanupFails(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "current.db")
	if err := os.WriteFile(dbPath, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	oldReplace, oldRestart, oldClose, oldRemove := restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars
	defer func() {
		restoreReplaceFile, restoreRestartProcess, restoreCloseDB, restoreRemoveSidecars = oldReplace, oldRestart, oldClose, oldRemove
	}()
	restoreCloseDB = func(*sql.DB) error { return nil }
	removeCalls := 0
	restoreRemoveSidecars = func(string) error {
		removeCalls++
		if removeCalls == 2 {
			return errors.New("injected rollback wal remove failure")
		}
		return nil
	}
	replaceCalls := 0
	restoreReplaceFile = func(string, string) error {
		replaceCalls++
		return errors.New("injected replace failure")
	}
	restoreRestartProcess = func() error {
		t.Fatal("process restarted after rollback sidecar cleanup failure")
		return nil
	}

	result := executeRestore(dbPath, "stage.db", "pre.db", nil, 1, "rollback-sidecar-failure", nil)
	if result.ReplaceErr == nil || result.SidecarErr == nil || result.RollbackErr == nil || result.RolledBack || !result.KeepGateClosed {
		t.Fatalf("rollback sidecar failure result = %+v", result)
	}
	if removeCalls != 2 || replaceCalls != 1 {
		t.Fatalf("removeCalls=%d replaceCalls=%d, want 2 and 1", removeCalls, replaceCalls)
	}
	data, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("main database changed after aborted rollback: %q", data)
	}
}

func TestExecuteRestoreReplacesDatabaseAndRestarts(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "current.db")
	prePath := filepath.Join(dir, "current.db.pre-restore-test")
	stageDir := t.TempDir()
	stagePath := filepath.Join(stageDir, "stage.db")
	for path, content := range map[string]string{
		dbPath:    "original",
		prePath:   "snapshot",
		stagePath: "restored",
	} {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	oldRestart, oldClose := restoreRestartProcess, restoreCloseDB
	defer func() {
		restoreRestartProcess, restoreCloseDB = oldRestart, oldClose
	}()
	restoreCloseDB = func(*sql.DB) error { return nil }
	cleanedUp := false
	restarted := false
	restoreRestartProcess = func() error {
		restarted = true
		if !cleanedUp {
			t.Error("restart happened before staged upload cleanup")
		}
		return nil
	}

	result := executeRestore(dbPath, stagePath, prePath, nil, 7, "success-restore", func() { cleanedUp = true })
	if result.CloseErr != nil || result.SidecarErr != nil || result.ReplaceErr != nil || result.RollbackErr != nil || result.RestartErr != nil {
		t.Fatalf("successful restore returned errors: %+v", result)
	}
	if !restarted || !cleanedUp {
		t.Fatalf("restarted=%v cleanedUp=%v, want both true", restarted, cleanedUp)
	}
	data, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "restored" {
		t.Fatalf("database after restore = %q, want restored", data)
	}
	if _, err := os.Stat(prePath); err != nil {
		t.Fatalf("pre-restore snapshot missing after success: %v", err)
	}
}

func TestRestoreDBRejectsConcurrentRestore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	restoreMu.Lock()
	defer restoreMu.Unlock()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/worklog/import/db", nil)
	restoreDB(nil)(c)
	if w.Code != http.StatusConflict {
		t.Fatalf("concurrent restore status = %d, want 409; body=%s", w.Code, w.Body.String())
	}
}

func createValidBackup(t *testing.T, withUpgradeRecords bool, versions ...string) string {
	t.Helper()
	return createBackup(t, true, withUpgradeRecords, versions...)
}

func createBackup(t *testing.T, withAmount, withUpgradeRecords bool, versions ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workRecordColumns := "id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL, worker_id INTEGER NOT NULL, date TEXT NOT NULL, type TEXT NOT NULL, quantity TEXT NOT NULL, unit_price_cents INTEGER NOT NULL DEFAULT 0"
	if withAmount {
		workRecordColumns += ", amount_cents INTEGER NOT NULL DEFAULT 0"
	}
	statements := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT NOT NULL, password TEXT NOT NULL, role TEXT NOT NULL, status INTEGER NOT NULL)`,
		`INSERT INTO users (id, username, password, role, status) VALUES (1, 'admin', 'hash', 'admin', 1)`,
		"CREATE TABLE work_records (" + workRecordColumns + ")",
		`CREATE TABLE workers (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL, name TEXT NOT NULL, status TEXT NOT NULL)`,
		`CREATE TABLE projects (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL, name TEXT NOT NULL, status TEXT NOT NULL)`,
	}
	if withUpgradeRecords {
		statements = append(statements, `CREATE TABLE upgrade_records (id INTEGER PRIMARY KEY, version TEXT NOT NULL, name TEXT, upgraded_at TEXT)`)
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range versions {
		if _, err := db.Exec("INSERT INTO upgrade_records (version) VALUES (?)", v); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func withVersion(t *testing.T, value string) {
	t.Helper()
	previous := version.Version
	version.Version = value
	t.Cleanup(func() { version.Version = previous })
}
