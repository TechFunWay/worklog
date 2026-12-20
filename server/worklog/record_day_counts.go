// record_day_counts.go — 记工页顶部日期条用：按日期汇总「已记了几个人」。
//
// 只做一条 GROUP BY 聚合，避免前端按日期逐天发请求或拉整张考勤网格。
// 口径与记工页当日列表保持一致：
//   - 按 user_id 做数据隔离；员工只统计自己绑定的工人档案（未绑定 fail closed）；
//   - 跟随记工页的工地上下文（全部 / 未分工地 / 指定工地）；
//   - 已审核 + 待审都算「已经记工」，被驳回的不算；休息记录也是记工；
//   - 人数按 worker_id 去重（同一个人当天记多笔只算 1 人），拍照考勤不算记工。
package worklog

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"smallgo/server/response"
)

type recordDayCountRow struct {
	Date        string `gorm:"column:date" json:"date"`
	WorkerCount int    `gorm:"column:worker_count" json:"worker_count"`
	RecordCount int    `gorm:"column:record_count" json:"record_count"`
}

// recordDayCounts GET /api/worklog/records/day-counts?start=&end=&project_id=
func recordDayCounts(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		dsUID := ac.scopeUser()
		start, end, ok := parseDateRange(c)
		if !ok {
			response.ErrorBadRequest(c, "时间段不正确：请提供 start/end（YYYY-MM-DD），起止顺序正确且不超过 731 天")
			return
		}
		pf, ok := parseProjectFilter(c)
		if !ok {
			response.ErrorBadRequest(c, "project_id 参数不正确")
			return
		}

		rows := make([]recordDayCountRow, 0)
		q := db.Model(&WorkRecord{}).
			Select("date, COUNT(DISTINCT worker_id) AS worker_count, COUNT(*) AS record_count").
			Where("user_id = ? AND date BETWEEN ? AND ?", dsUID, start, end).
			Where("status IN ?", []string{RecordStatusApproved, RecordStatusPending})
		if sw, scoped := ac.workerScope(); scoped {
			q = q.Where("worker_id = ?", sw)
		}
		q = pf.apply(q)
		if err := q.Group("date").Order("date ASC").Scan(&rows).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		response.Success(c, gin.H{
			"start":      start,
			"end":        end,
			"project_id": pf.echoID(),
			"days":       rows,
		})
	}
}
