package worklog

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// setupRoutes 注册业务路由（认证组，user_id 数据隔离由各 handler 保证）。
func setupRoutes(api *gin.RouterGroup, db *gorm.DB) {
	autoExportDB = db // 供定时导出任务使用
	g := api.Group("/worklog")

	// 基础档案
	g.GET("/workers", listWorkers(db))
	g.POST("/workers", createWorker(db))
	g.PUT("/workers/:id", updateWorker(db))
	g.GET("/workers/:id/pii", workerPII(db)) // 敏感信息只给老板，列表只下发掩码
	g.DELETE("/workers/:id", deleteWorker(db))
	g.GET("/projects", listProjects(db))
	g.POST("/projects", createProject(db))
	g.PUT("/projects/:id", updateProject(db))
	g.DELETE("/projects/:id", deleteProject(db))
	g.GET("/projects/:id/prices", projectPrices(db))
	g.PUT("/projects/:id/prices", updateProjectPrices(db))
	g.GET("/effective-price", effectivePrice(db))
	// 班次规则（小时折天）：老板维护，全局共享
	g.GET("/shift-rules", listShiftRules(db))
	g.POST("/shift-rules", createShiftRule(db))
	g.PUT("/shift-rules/:id", updateShiftRule(db))
	g.DELETE("/shift-rules/:id", deleteShiftRule(db))
	g.GET("/piece-items", listPieceItems(db))
	g.POST("/piece-items", createPieceItem(db))
	g.PUT("/piece-items/:id", updatePieceItem(db))
	g.DELETE("/piece-items/:id", deletePieceItem(db))

	// 记工
	g.GET("/records", recordsByDate(db))
	g.GET("/records/list", listRecords(db))
	g.GET("/records/day-counts", recordDayCounts(db)) // 日期条：每日已记工人数
	g.POST("/records", createRecord(db))
	g.POST("/records/batch", batchCreateRecords(db))
	g.PUT("/records/:id", updateRecord(db))
	g.DELETE("/records/:id", deleteRecord(db))

	// 扫码报工：报工码管理与班组审核
	g.GET("/entry-codes", listEntryCodes(db))
	g.POST("/entry-codes", createEntryCode(db))
	g.PUT("/entry-codes/:id", updateEntryCode(db))
	g.DELETE("/entry-codes/:id", deleteEntryCode(db))
	g.POST("/entry-codes/:id/rotate-token", rotateEntryCodeToken(db))
	g.GET("/review/summary", reviewSummary(db))
	g.GET("/review/records", listReviewRecords(db))
	g.POST("/review/approve", approveRecords(db))
	g.POST("/review/reject", rejectRecords(db))

	// 借支
	g.GET("/advances", listAdvances(db))
	g.POST("/advances", createAdvance(db))
	g.DELETE("/advances/:id", deleteAdvance(db))

	// 结算
	g.GET("/settlements", listSettlements(db))
	g.GET("/settlements/unsettled", unsettledList(db))
	g.GET("/settlements/unsettled-projects", unsettledProjects(db))
	g.GET("/settlements/preview", settlementPreview(db))
	g.POST("/settlements", createSettlement(db))
	g.POST("/settlements/batch", batchSettlement(db))
	g.GET("/settlements/due", settlementsDue(db)) // 欠薪看板（必须在 /:id 之前声明）
	g.GET("/settlements/:id", getSettlement(db))
	g.PUT("/settlements/:id/note", updateSettlementNote(db))
	g.PUT("/settlements/:id/adjust", updateSettlementAdjust(db))
	g.DELETE("/settlements/:id", revertSettlement(db))
	// 付款流水：工资分几次给（v0.6.0 粉丝反馈「不一定一次性结算完」）
	g.GET("/settlements/:id/payments", listSettlementPayments(db))
	g.POST("/settlements/:id/payments", createPayment(db))
	g.DELETE("/settlements/:id/payments/:pid", deletePayment(db))

	// 统计与考勤
	g.GET("/stats/dashboard", statsDashboard(db))
	g.GET("/stats/monthly", statsMonthly(db))
	g.GET("/stats/range", statsRange(db))
	g.GET("/stats/project", statsByProject(db))
	g.GET("/attendance", statsAttendance(db))
	g.GET("/attendance/range", statsAttendanceRange(db))
	g.GET("/attendance/reconcile", statsReconcile(db))
	g.GET("/attendance/grid", statsAttendanceGrid(db))
	// 规则中心：结构化业务规则、作用域、优先级、生效时间与审计。
	g.GET("/rules", listBusinessRules(db))
	g.POST("/rules", createBusinessRule(db))
	g.PUT("/rules/:id", updateBusinessRule(db))
	g.DELETE("/rules/:id", deleteBusinessRule(db))
	g.GET("/rules/:id/audits", listBusinessRuleAudits(db))
	g.GET("/rules/resolve", resolveBusinessRuleHandler(db))

	// 考勤申诉/更正：工人可提交，老板/班组长审核；不自动改工资。
	g.GET("/attendance/appeals", listAttendanceAppeals(db))
	g.GET("/attendance/appeals/slots", attendanceAppealSlots(db))
	g.POST("/attendance/appeals", createAttendanceAppeal(db))
	g.POST("/attendance/appeals/:id/review", reviewAttendanceAppeal(db))

	// 拍照考勤：浏览器本地识别人脸，只上传确认后的工人名单。
	g.GET("/attendance/photo/sessions", listPhotoAttendanceSessions(db))
	g.POST("/attendance/photo/confirm", confirmPhotoAttendance(db))
	g.POST("/attendance/photo/sessions/:id/revoke", revokePhotoAttendanceSession(db))

	// 角色与班组
	g.GET("/me", handleMe(db))
	g.GET("/team", getTeam(db))
	g.GET("/teams", listTeams(db))
	g.POST("/teams", createTeam(db))
	g.PUT("/teams/:id", updateTeam(db))
	g.DELETE("/teams/:id", deleteTeam(db))
	g.POST("/team/join", joinTeam(db))
	g.POST("/team/members", addTeamMember(db))
	g.GET("/team/invite-users", searchInviteUsers(db))
	g.PUT("/team/members/:id/role", updateMemberRole(db))
	g.PUT("/team/members/:id/wage", updateMemberWage(db))
	g.DELETE("/team/members/:id", removeMember(db))
	g.DELETE("/team/leave", leaveTeam(db))
	g.DELETE("/team", disbandTeam(db))

	// 导出（本人数据）
	g.GET("/export/records.csv", exportRecordsCSV(db))
	g.GET("/export/monthly.csv", exportMonthlyCSV(db))
	g.GET("/export/attendance.csv", exportAttendanceCSV(db))
	g.GET("/export/reconcile.csv", exportReconcileCSV(db))
	g.GET("/export/attendance.xlsx", exportAttendanceXLSX(db))
	g.GET("/export/advances.csv", exportAdvancesCSV(db))
	g.GET("/export/settlements.csv", exportSettlementsCSV(db))
	g.GET("/export/json", exportJSON(db))

	// 定时导出与导出目录选择（v0.6.1）
	g.POST("/auto-export/run", runAutoExportNow(db))
	g.GET("/fs/list", fsListDirs(db))
	g.POST("/fs/mkdir", fsMkdir(db))

	// 导出到 NAS 文件夹（Excel / 图片）与导出文件管理
	g.POST("/attendance/save-xlsx", saveNasAttendanceXLSX(db))
	g.POST("/attendance/save-image", saveNasAttendanceImage(db))
	g.GET("/exports", nasExportList(db))
	g.GET("/exports/info", nasExportInfo(db))
	g.GET("/exports/download", nasExportDownload(db))
	g.POST("/exports/remove", nasExportRemove(db))
}

// setupAdminRoutes 管理员路由（全库备份下载与恢复导入）。
func setupAdminRoutes(admin *gin.RouterGroup, db *gorm.DB) {
	admin.GET("/worklog/export/db", exportDB(db))
	admin.POST("/worklog/import/db", restoreDB(db))
}
