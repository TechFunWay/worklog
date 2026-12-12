package worklog

import (
	"testing"

	"gorm.io/gorm"
)

// TestRestNotDoubleCountedWhenSameDayHasWork 锁死 2026-12-12 七维复查的统计修复：
// 产品允许同一天既有半天记工、又记一条休息（考勤导出按行展示），
// 但月度合计必须一天只算一类，否则会出现「出勤 + 休息 > 当月天数」。
func TestRestNotDoubleCountedWhenSameDayHasWork(t *testing.T) {
	db, uid := newSettleTestDB(t)

	worker := Worker{UserID: uid, Name: "半天工人", WorkerNo: "R1", DailyWageCents: 30000}
	if err := db.Create(&worker).Error; err != nil {
		t.Fatal(err)
	}
	rows := []WorkRecord{
		{UserID: uid, WorkerID: worker.ID, Date: "2047-09-02", Type: TypeDay, Quantity: "0.5", UnitPriceCents: 30000, AmountCents: 15000, Status: RecordStatusApproved},
		{UserID: uid, WorkerID: worker.ID, Date: "2047-09-02", Type: TypeRest, Quantity: "0"},
		// 纯休息的一天，应该被计一次休息
		{UserID: uid, WorkerID: worker.ID, Date: "2047-09-03", Type: TypeRest, Quantity: "0"},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	grid, err := buildAttendanceGrid(db, &attendanceExportSpec{
		dsUID: uid, start: "2047-09-01", end: "2047-09-30", year: 2047, month: 9,
	})
	if err != nil {
		t.Fatalf("构建考勤网格失败：%v", err)
	}
	if len(grid.Workers) != 1 {
		t.Fatalf("预期 1 行工人，实际 %d", len(grid.Workers))
	}
	totals := grid.Workers[0].Totals
	if totals.AttendDays != 1 {
		t.Fatalf("出勤天应为 1，实际 %d", totals.AttendDays)
	}
	if totals.RestCount != 1 {
		t.Fatalf("休息应只计纯休息那一天（1），实际 %d", totals.RestCount)
	}
	if totals.AttendDays+totals.RestCount > 30 {
		t.Fatalf("出勤 + 休息(%d) 超过 9 月天数", totals.AttendDays+totals.RestCount)
	}
}

var _ = gorm.ErrRecordNotFound
