package worklog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"smallgo/server/config"
	"smallgo/server/logger"
	"smallgo/server/response"
	"smallgo/server/server"
	"smallgo/server/version"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var (
	// restoreMu 只允许一个恢复任务从上传校验一直持有到后台替换/重启结束。
	restoreMu sync.Mutex

	// 后台恢复的副作用集中在这些函数变量中，便于测试替换失败与回滚路径。
	restoreReplaceFile    = replaceFile
	restoreRestartProcess = restartProcess
	restoreCloseDB        = func(db *sql.DB) error { return db.Close() }
	restoreRemoveSidecars = removeSQLiteSidecars
)

type restoreRunResult struct {
	CloseErr       error
	SidecarErr     error
	ReplaceErr     error
	RollbackErr    error
	RestartErr     error
	RolledBack     bool
	KeepGateClosed bool
}

// restoreDB 管理员上传 .db 备份恢复全库，与 exportDB 的快照下载对称。
// 流程：校验备份 → 关闭写门禁并等待在途写结束 → 当前库 VACUUM 快照 → 停连接、
// 原子替换数据库文件 → 重启进程。重启后 AutoMigrate / RunUpgrades 会把旧版本
// 备份补齐到当前结构。替换失败时用 prePath 自动回滚并重启，绝不截断原库。
func restoreDB(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !restoreMu.TryLock() {
			response.Error(c, http.StatusConflict, http.StatusConflict, "已有恢复任务正在进行，请勿重复提交")
			return
		}
		lockHeld := true
		defer func() {
			if lockHeld {
				restoreMu.Unlock()
			}
		}()

		file, err := c.FormFile("file")
		if err != nil {
			response.ErrorBadRequest(c, "请选择要恢复的 .db 备份文件")
			return
		}
		if !strings.EqualFold(filepath.Ext(file.Filename), ".db") {
			response.ErrorBadRequest(c, "只允许上传 .db 备份文件")
			return
		}
		if file.Size > 512<<20 {
			response.ErrorBadRequest(c, "备份文件过大（上限 512MB）")
			return
		}

		dbPath := config.C.DBPath
		if dbPath == "" {
			response.ErrorInternal(c, "未配置数据库路径")
			return
		}

		tmpDir, err := os.MkdirTemp("", "worklog-restore-*")
		if err != nil {
			response.ErrorInternal(c, "恢复失败")
			return
		}
		stagePath := filepath.Join(tmpDir, "restore.db")
		if err := c.SaveUploadedFile(file, stagePath); err != nil {
			os.RemoveAll(tmpDir)
			response.ErrorInternal(c, "保存上传文件失败")
			return
		}
		if err := os.Chmod(stagePath, 0600); err != nil {
			os.RemoveAll(tmpDir)
			response.ErrorInternal(c, "收紧上传文件权限失败")
			return
		}

		if err := validateBackupDB(stagePath); err != nil {
			os.RemoveAll(tmpDir)
			response.ErrorBadRequest(c, err.Error())
			return
		}
		if err := normalizeLegacyBackup(stagePath); err != nil {
			os.RemoveAll(tmpDir)
			response.ErrorBadRequest(c, "旧版备份结构升级失败："+err.Error())
			return
		}

		sqlDB, err := db.DB()
		if err != nil {
			os.RemoveAll(tmpDir)
			response.ErrorInternal(c, "恢复失败")
			return
		}
		if err := server.BeginRestore(); err != nil {
			os.RemoveAll(tmpDir)
			response.Error(c, http.StatusServiceUnavailable, http.StatusServiceUnavailable, "服务正在恢复数据库，请稍后重试")
			return
		}
		gateHeld := true
		defer func() {
			if gateHeld {
				server.EndRestore()
			}
		}()

		operatorUserID := currentUID(c)
		restoreID := strings.TrimSpace(c.GetHeader("X-Request-ID"))
		if restoreID == "" {
			restoreID = fmt.Sprintf("restore-%d", time.Now().UnixNano())
		}

		// 恢复前把当前数据库做成一份完整快照留在同目录，误恢复时还能救回来。
		prePath, err := createPreRestoreSnapshot(dbPath, sqlDB)
		if err != nil {
			os.RemoveAll(tmpDir)
			response.ErrorInternal(c, "备份当前数据失败，已中止恢复")
			return
		}
		logRestoreEvent("INFO", "backup_restore_snapshot", "success", restoreLogFields(operatorUserID, restoreID, prePath, nil))

		// 门禁和恢复锁交给后台任务持有；HTTP 处理器只负责 accepted 响应。
		lockHeld = false
		gateHeld = false
		go func() {
			defer restoreMu.Unlock()
			defer os.RemoveAll(tmpDir)

			// 留出时间让 HTTP 响应先写回客户端，再动数据库与进程。
			time.Sleep(800 * time.Millisecond)
			result := executeRestore(dbPath, stagePath, prePath, sqlDB, operatorUserID, restoreID, func() { os.RemoveAll(tmpDir) })
			if !result.KeepGateClosed && result.RestartErr == nil {
				server.EndRestore()
			}
		}()

		response.Success(c, gin.H{
			"message":            "备份校验通过，服务正在恢复数据并重启，页面将自动刷新",
			"pre_restore_backup": filepath.Base(prePath),
		})
	}
}

// createPreRestoreSnapshot 使用 CreateTemp 预留唯一名称，再让 SQLite 写入快照。
// 同目录存放保证后续回滚也能走同文件系统原子替换。
func createPreRestoreSnapshot(dbPath string, sqlDB *sql.DB) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(dbPath), "."+filepath.Base(dbPath)+".pre-restore-*")
	if err != nil {
		return "", err
	}
	prePath := f.Name()
	if err := f.Close(); err != nil {
		os.Remove(prePath)
		return "", err
	}
	// VACUUM INTO 要求目标不存在（或为空），先移除占位文件；恢复锁保证本进程
	// 内不会重复使用该随机名称。
	if err := os.Remove(prePath); err != nil {
		return "", err
	}
	if _, err := sqlDB.ExecContext(context.Background(), "VACUUM INTO ?", prePath); err != nil {
		os.Remove(prePath)
		return "", err
	}
	if err := os.Chmod(prePath, 0600); err != nil {
		os.Remove(prePath)
		return "", err
	}
	return prePath, nil
}

func executeRestore(dbPath, stagePath, prePath string, sqlDB *sql.DB, operatorUserID uint, restoreID string, cleanup func()) restoreRunResult {
	var result restoreRunResult
	if err := restoreCloseDB(sqlDB); err != nil {
		result.CloseErr = err
		logRestoreEvent("ERROR", "backup_restore", "failed", restoreLogFields(operatorUserID, restoreID, prePath, map[string]interface{}{
			"stage": "close_db",
			"error": err,
		}))
		// 没有替换主库，不需要也不能用快照覆盖它；直接重启让操作系统释放句柄。
		runRestoreCleanup(cleanup)
		result.RestartErr = restartAfterRestore(prePath, operatorUserID, restoreID)
		result.KeepGateClosed = result.RestartErr != nil
		return result
	}

	if err := restoreRemoveSidecars(dbPath); err != nil {
		result.SidecarErr = err
		result.KeepGateClosed = true
		logRestoreEvent("ERROR", "backup_restore", "failed", restoreLogFields(operatorUserID, restoreID, prePath, map[string]interface{}{
			"stage": "remove_sidecars",
			"error": err,
		}))
		// 主库未被替换，但旧 WAL/SHM 仍可能危险地重放；保持写门禁关闭，等待人工处理。
		runRestoreCleanup(cleanup)
		return result
	}

	if err := restoreReplaceFile(stagePath, dbPath); err != nil {
		result.ReplaceErr = err
		logRestoreEvent("ERROR", "backup_restore", "failed", restoreLogFields(operatorUserID, restoreID, prePath, map[string]interface{}{
			"stage": "replace_db",
			"error": err,
		}))
		result.rollbackAndRestart(dbPath, prePath, operatorUserID, restoreID, cleanup)
		return result
	}

	logRestoreEvent("INFO", "backup_restore", "success", restoreLogFields(operatorUserID, restoreID, prePath, nil))
	runRestoreCleanup(cleanup)
	result.RestartErr = restartAfterRestore(prePath, operatorUserID, restoreID)
	result.KeepGateClosed = result.RestartErr != nil
	return result
}

func (r *restoreRunResult) rollbackAndRestart(dbPath, prePath string, operatorUserID uint, restoreID string, cleanup func()) {
	// 回滚同样先确保旧 WAL/SHM 已清除；清不掉时绝不能把快照换进去再重启，
	// 否则旧 WAL 可能被应用到快照。
	if err := restoreRemoveSidecars(dbPath); err != nil {
		r.SidecarErr = err
		r.RollbackErr = err
		r.KeepGateClosed = true
		logRestoreEvent("ERROR", "backup_restore_rollback", "aborted", restoreLogFields(operatorUserID, restoreID, prePath, map[string]interface{}{
			"stage": "remove_sidecars",
			"error": err,
		}))
		runRestoreCleanup(cleanup)
		return
	}

	r.RollbackErr = restoreReplaceFile(prePath, dbPath)
	r.RolledBack = r.RollbackErr == nil
	if r.RollbackErr != nil {
		logRestoreEvent("ERROR", "backup_restore_rollback", "failed", restoreLogFields(operatorUserID, restoreID, prePath, map[string]interface{}{
			"error": r.RollbackErr,
		}))
	} else {
		logRestoreEvent("WARN", "backup_restore_rollback", "success", restoreLogFields(operatorUserID, restoreID, prePath, nil))
	}
	runRestoreCleanup(cleanup)
	r.RestartErr = restartAfterRestore(prePath, operatorUserID, restoreID)
	r.KeepGateClosed = r.RestartErr != nil
}

func runRestoreCleanup(cleanup func()) {
	if cleanup != nil {
		cleanup()
	}
}

func restartAfterRestore(prePath string, operatorUserID uint, restoreID string) error {
	logRestoreEvent("INFO", "backup_restore_restart", "dispatching", restoreLogFields(operatorUserID, restoreID, prePath, nil))
	if err := restoreRestartProcess(); err != nil {
		logRestoreEvent("ERROR", "backup_restore_restart", "failed", restoreLogFields(operatorUserID, restoreID, prePath, map[string]interface{}{
			"error": err,
		}))
		return err
	}
	logRestoreEvent("INFO", "backup_restore_restart", "success", restoreLogFields(operatorUserID, restoreID, prePath, nil))
	return nil
}

func restoreLogFields(operatorUserID uint, restoreID, prePath string, extra map[string]interface{}) map[string]interface{} {
	fields := map[string]interface{}{
		"operator_user_id":   operatorUserID,
		"restore_id":         restoreID,
		"pre_restore_backup": filepath.Base(prePath),
	}
	for key, value := range extra {
		fields[key] = value
	}
	return fields
}

func removeSQLiteSidecars(dbPath string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		path := dbPath + suffix
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
	}
	return nil
}

// validateBackupDB 只读打开上传的备份做完整校验：是合法 SQLite、结构完好、
// 带本应用用户与核心业务表/关键列，并且升级版本不高于当前运行版本。
func validateBackupDB(path string) error {
	vdb, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return errors.New("不是有效的 SQLite 数据库文件")
	}
	defer vdb.Close()
	vdb.SetMaxOpenConns(1)

	var check string
	if err := vdb.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		return errors.New("备份文件已损坏，无法用于恢复")
	}
	if err := validateBackupTables(vdb); err != nil {
		return err
	}

	var users int
	if err := vdb.QueryRow("SELECT count(*) FROM users").Scan(&users); err != nil || users < 1 {
		return errors.New("备份中缺少用户数据，不是本应用的完整备份")
	}
	maxVersion, err := validateBackupVersion(vdb)
	if err != nil {
		return err
	}
	// v0.6.0 起 amount_cents 成为金额真相；更早备份可能没有该列，交给
	// normalizeLegacyBackup 在暂存库中按“数量 × 单价”补齐，再走 AutoMigrate/backfill。
	if maxVersion != "" && isComparableBackupVersion(maxVersion) && compareBackupVersions(maxVersion, "0.6.0") >= 0 {
		if err := validateBackupColumn(vdb, "work_records", "amount_cents"); err != nil {
			return err
		}
	}
	return nil
}

// normalizeLegacyBackup 为 pre-0.6/未知旧备份补齐 amount_cents。旧版口径是
// amount = 数量 × 单价（四舍五入到分），且没有补贴/扣款；补齐后 AutoMigrate 添加
// wage/subsidy/deduct 列，backfillV06 会把 amount 复制为 wage、后两项补 0。
func normalizeLegacyBackup(path string) error {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	hasAmount, err := backupHasColumn(db, "work_records", "amount_cents")
	if err != nil {
		return err
	}
	if hasAmount {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("ALTER TABLE work_records ADD COLUMN amount_cents INTEGER"); err != nil {
		return err
	}

	rows, err := tx.Query("SELECT id, quantity, unit_price_cents FROM work_records")
	if err != nil {
		return err
	}
	type amountUpdate struct {
		id     int64
		amount int64
	}
	updates := make([]amountUpdate, 0)
	for rows.Next() {
		var id int64
		var quantity string
		var unitPrice sql.NullInt64
		if err := rows.Scan(&id, &quantity, &unitPrice); err != nil {
			rows.Close()
			return err
		}
		q, ok := new(big.Rat).SetString(strings.TrimSpace(quantity))
		if !ok {
			rows.Close()
			return fmt.Errorf("work_records 第 %d 条数量无效", id)
		}
		amount, err := computeAmountCentsChecked(q, unitPrice.Int64)
		if err != nil {
			rows.Close()
			return fmt.Errorf("work_records 第 %d 条金额无效: %w", id, err)
		}
		updates = append(updates, amountUpdate{id: id, amount: amount})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, update := range updates {
		if _, err := tx.Exec("UPDATE work_records SET amount_cents = ? WHERE id = ?", update.amount, update.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var requiredBackupTables = []struct {
	name    string
	columns []string
}{
	{name: "users", columns: []string{"id", "username", "password", "role", "status"}},
	{name: "work_records", columns: []string{"id", "user_id", "worker_id", "date", "type", "quantity"}},
	{name: "workers", columns: []string{"id", "user_id", "name", "status"}},
	{name: "projects", columns: []string{"id", "user_id", "name", "status"}},
}

func validateBackupTables(vdb *sql.DB) error {
	for _, required := range requiredBackupTables {
		var tables int
		if err := vdb.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", required.name).Scan(&tables); err != nil || tables == 0 {
			return fmt.Errorf("备份缺少 %s 表，不是本应用的完整备份", required.name)
		}

		rows, err := vdb.Query(`PRAGMA table_info("` + required.name + `")`)
		if err != nil {
			return fmt.Errorf("读取备份 %s 表结构失败", required.name)
		}
		columns := make(map[string]bool)
		for rows.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue sql.NullString
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				rows.Close()
				return fmt.Errorf("读取备份 %s 表结构失败", required.name)
			}
			columns[name] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("读取备份 %s 表结构失败", required.name)
		}
		rows.Close()
		for _, column := range required.columns {
			if !columns[column] {
				return fmt.Errorf("备份 %s 表缺少关键列 %s", required.name, column)
			}
		}
	}
	return nil
}

func backupHasColumn(vdb *sql.DB, table, column string) (bool, error) {
	rows, err := vdb.Query(`PRAGMA table_info("` + table + `")`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func validateBackupColumn(vdb *sql.DB, table, column string) error {
	rows, err := vdb.Query(`PRAGMA table_info("` + table + `")`)
	if err != nil {
		return fmt.Errorf("读取备份 %s 表结构失败", table)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return fmt.Errorf("读取备份 %s 表结构失败", table)
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("读取备份 %s 表结构失败", table)
	}
	return fmt.Errorf("备份 %s 表缺少关键列 %s", table, column)
}

func validateBackupVersion(vdb *sql.DB) (string, error) {
	var tables int
	if err := vdb.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'upgrade_records'").Scan(&tables); err != nil {
		return "", fmt.Errorf("读取备份升级版本失败")
	}
	if tables == 0 {
		// 老备份可能没有升级记录表；重启后的 AutoMigrate/RunUpgrades 会补齐。
		return "", nil
	}

	rows, err := vdb.Query(`PRAGMA table_info("upgrade_records")`)
	if err != nil {
		return "", fmt.Errorf("读取备份升级版本失败")
	}
	hasVersion := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return "", fmt.Errorf("读取备份升级版本失败")
		}
		if name == "version" {
			hasVersion = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", fmt.Errorf("读取备份升级版本失败")
	}
	rows.Close()
	if !hasVersion {
		return "", fmt.Errorf("备份 upgrade_records 表缺少 version 列")
	}

	rows, err = vdb.Query("SELECT version FROM upgrade_records")
	if err != nil {
		return "", fmt.Errorf("读取备份升级版本失败")
	}
	defer rows.Close()
	maxVersion := ""
	for rows.Next() {
		var candidate string
		if err := rows.Scan(&candidate); err != nil {
			return "", fmt.Errorf("读取备份升级版本失败")
		}
		if candidate == "" {
			continue
		}
		if maxVersion == "" || compareBackupVersions(candidate, maxVersion) > 0 {
			maxVersion = candidate
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("读取备份升级版本失败")
	}
	if maxVersion != "" && isComparableBackupVersion(version.Version) && compareBackupVersions(maxVersion, version.Version) > 0 {
		return "", fmt.Errorf("备份数据库版本 %s 高于当前服务版本 %s，拒绝恢复", maxVersion, version.Version)
	}
	return maxVersion, nil
}

// isComparableBackupVersion 只对纯数字点分版本启用上限判断。开发构建常用
// version="dev"，它没有可比较的版本号；此时拒绝所有 0.x 备份会让 go run 无法恢复。
func isComparableBackupVersion(value string) bool {
	value = strings.TrimPrefix(strings.TrimPrefix(value, "v"), "V")
	if value == "" {
		return false
	}
	for _, part := range strings.Split(value, ".") {
		if _, err := strconv.Atoi(part); err != nil {
			return false
		}
	}
	return true
}

// compareBackupVersions 与 database.compareVersions 保持相同口径：按点分段做
// 数值比较，并容忍版本号前的 v/V 前缀，避免 0.10.0 被误判为小于 0.9.0。
func compareBackupVersions(a, b string) int {
	a = strings.TrimPrefix(strings.TrimPrefix(a, "v"), "V")
	b = strings.TrimPrefix(strings.TrimPrefix(b, "v"), "V")
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		ai, bi := 0, 0
		if i < len(as) {
			ai, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bi, _ = strconv.Atoi(bs[i])
		}
		if ai < bi {
			return -1
		}
		if ai > bi {
			return 1
		}
	}
	return 0
}

// replaceFile 把源文件复制到目标同目录的临时文件，Sync 后原子 rename。
// 任何复制/同步/关闭失败都只会删除临时文件，不会创建或截断目标数据库。
func replaceFile(src, dst string) (err error) {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("restore source is not a regular file: %s", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	dstMode := os.FileMode(0600)
	if dstInfo, err := os.Stat(dst); err == nil {
		dstMode = dstInfo.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".restore-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmp != nil {
			tmp.Close()
		}
		if err != nil {
			os.Remove(tmpPath)
		}
	}()

	if _, err = io.Copy(tmp, in); err != nil {
		return err
	}
	// 临时恢复文件在复制期间保持 0600； rename 前恢复原数据库权限。
	if err = tmp.Chmod(dstMode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		tmp = nil
		return err
	}
	tmp = nil
	if err = os.Rename(tmpPath, dst); err != nil {
		return err
	}
	return nil
}

// logRestoreEvent 输出单行 JSON 结构化日志，确保后台成功、失败与回滚都有可
// 检索结果，而不是 HTTP 返回后流程变成黑盒。
func logRestoreEvent(level, event, status string, fields map[string]interface{}) {
	payload := map[string]interface{}{
		"event":  event,
		"status": status,
		"time":   time.Now().UTC().Format(time.RFC3339Nano),
	}
	for key, value := range fields {
		if err, ok := value.(error); ok {
			value = err.Error()
		}
		payload[key] = value
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		logger.Error("恢复日志序列化失败: %v", err)
		return
	}
	switch strings.ToUpper(level) {
	case "ERROR":
		logger.Error("%s", encoded)
	case "WARN":
		logger.Warn("%s", encoded)
	case "AUDIT":
		logger.Audit("%s", encoded)
	default:
		logger.Info("%s", encoded)
	}
}
