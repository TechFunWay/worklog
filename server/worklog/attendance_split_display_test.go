package worklog

import (
	"net/http"
	"testing"
)

func TestAttendanceGridTextUsesExplicitSplitAndPhotoFlags(t *testing.T) {
	tests := []struct {
		name string
		cell attendanceGridCell
		want string
	}{
		{
			name: "工时统计拆项",
			cell: attendanceGridCell{Days: 3, Hours: 12, NormalDays: 1, OvertimeDays: 2, TotalDays: 3, HasWork: true},
			want: "正常 1 天 + 加班 2 天 = 合计 3 天 12时",
		},
		{
			name: "旧点工展示不变",
			cell: attendanceGridCell{Days: 1.5, HasWork: true},
			want: "1.5工",
		},
		{
			name: "纯拍照不显示合成工天",
			cell: attendanceGridCell{Days: 1, RecordCount: 1, PhotoCheckin: true, PhotoOnly: true},
			want: "打卡",
		},
		{
			name: "零应得真实记工叠加拍照仍显示工天",
			cell: attendanceGridCell{Days: 1, AmountCents: 0, RecordCount: 1, HasWork: true, PhotoCheckin: true, PhotoOnly: false},
			want: "1工 打卡",
		},
		{
			name: "零应得工时统计叠加拍照仍显示拆项",
			cell: attendanceGridCell{Days: 2, Hours: 8, NormalDays: 1, OvertimeDays: 1, TotalDays: 2, HasWork: true, PhotoCheckin: true, PhotoOnly: false},
			want: "正常 1 天 + 加班 1 天 = 合计 2 天 8时 打卡",
		},
		{
			name: "休息叠加拍照同时标记",
			cell: attendanceGridCell{Days: 1, Rest: true, RecordCount: 1, PhotoCheckin: true, PhotoOnly: true},
			want: "休 打卡",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := attendanceGridText(&tt.cell); got != tt.want {
				t.Fatalf("attendanceGridText() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAttendanceGridAndMonthExposeSplitAndPhotoFlags(t *testing.T) {
	r, db := setupTest(t)
	workerID := photoTestWorker(t, r, "拆项打卡工人")
	projectID := photoTestProject(t, r)

	records := []WorkRecord{
		{
			UserID: 1, WorkerID: workerID, ProjectID: &projectID, Date: "2026-12-08", Type: TypeHour2DaySplit,
			Quantity: "12", NormalDays: 1, OvertimeDayCount: 2, TotalDays: 3, AmountCents: 0, Status: RecordStatusApproved,
		},
		{
			UserID: 1, WorkerID: workerID, ProjectID: &projectID, Date: "2026-12-09", Type: TypeDay,
			Quantity: "1", AmountCents: 0, Status: RecordStatusApproved,
		},
		{
			UserID: 1, WorkerID: workerID, ProjectID: &projectID, Date: "2026-12-10", Type: TypeHour,
			Quantity: "2", AmountCents: 0, Status: RecordStatusApproved,
		},
	}
	for i := range records {
		if err := db.Create(&records[i]).Error; err != nil {
			t.Fatalf("创建记工记录: %v", err)
		}
	}

	for i, date := range []string{"2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11"} {
		photoConfirm(t, r, "split-photo-"+itoa(i), date, PhotoSlotMorning, projectID, []uint{workerID})
	}
	photoConfirm(t, r, "split-photo-extra", "2026-12-11", PhotoSlotAfternoon, projectID, []uint{workerID})

	w, out := doReq(r, http.MethodGet, "/api/worklog/attendance/grid?start=2026-12-08&end=2026-12-11&worker_id="+itoa(int(workerID)), 1, nil)
	data := mustOK(t, w, out, "考勤网格")
	rows := data["workers"].([]interface{})
	if len(rows) != 1 {
		t.Fatalf("考勤网格工人数 = %d, want 1", len(rows))
	}
	row := rows[0].(map[string]interface{})
	cells := gridCellsByDate(t, row)

	split := cells["2026-12-08"]
	assertNum(t, split, "normal_days", 1, "工时统计")
	assertNum(t, split, "overtime_days", 2, "工时统计")
	assertNum(t, split, "total_days", 3, "工时统计")
	assertNum(t, split, "days", 3, "工时统计")
	assertBool(t, split, "has_work", true, "工时统计")
	assertBool(t, split, "photo_only", false, "工时统计")
	assertBool(t, split, "photo_checkin", true, "工时统计")

	zeroDay := cells["2026-12-09"]
	assertNum(t, zeroDay, "days", 1, "零应得点工")
	assertNum(t, zeroDay, "amount_cents", 0, "零应得点工")
	assertBool(t, zeroDay, "has_work", true, "零应得点工")
	assertBool(t, zeroDay, "photo_only", false, "零应得点工")

	zeroHour := cells["2026-12-10"]
	assertNum(t, zeroHour, "hours", 2, "零应得计时")
	assertBool(t, zeroHour, "has_work", true, "零应得计时")
	assertBool(t, zeroHour, "photo_only", false, "零应得计时")

	photoOnly := cells["2026-12-11"]
	assertNum(t, photoOnly, "days", 1, "纯拍照")
	assertBool(t, photoOnly, "has_work", false, "纯拍照")
	assertBool(t, photoOnly, "photo_only", true, "纯拍照")
	assertBool(t, photoOnly, "photo_checkin", true, "纯拍照")
	if got := len(photoOnly["checkin_slots"].([]interface{})); got != 2 {
		t.Fatalf("同日早晚两场应保留两个打卡场次，实际 %d", got)
	}

	totals := row["totals"].(map[string]interface{})
	assertNum(t, totals, "attend_days", 4, "网格合计")
	assertNum(t, totals, "days", 5, "网格合计")
	assertNum(t, totals, "photo_checkin_days", 4, "网格合计")

	w, out = doReq(r, http.MethodGet, "/api/worklog/attendance?worker_id="+itoa(int(workerID))+"&year=2026&month=12", 1, nil)
	data = mustOK(t, w, out, "月度考勤")
	monthCells := map[string]map[string]interface{}{}
	for _, raw := range data["cells"].([]interface{}) {
		cell := raw.(map[string]interface{})
		monthCells[cell["date"].(string)] = cell
	}
	assertNum(t, monthCells["2026-12-08"], "normal_days", 1, "月度工时统计")
	assertNum(t, monthCells["2026-12-08"], "overtime_days", 2, "月度工时统计")
	assertNum(t, monthCells["2026-12-08"], "total_days", 3, "月度工时统计")
	assertBool(t, monthCells["2026-12-08"], "has_work", true, "月度工时统计")
	assertBool(t, monthCells["2026-12-08"], "photo_only", false, "月度工时统计")
	assertBool(t, monthCells["2026-12-09"], "has_work", true, "月度零应得点工")
	assertBool(t, monthCells["2026-12-09"], "photo_only", false, "月度零应得点工")
	assertBool(t, monthCells["2026-12-11"], "has_work", false, "月度纯拍照")
	assertBool(t, monthCells["2026-12-11"], "photo_only", true, "月度纯拍照")
}

func gridCellsByDate(t *testing.T, row map[string]interface{}) map[string]map[string]interface{} {
	t.Helper()
	out := map[string]map[string]interface{}{}
	for _, raw := range row["cells"].([]interface{}) {
		cell := raw.(map[string]interface{})
		out[cell["date"].(string)] = cell
	}
	return out
}

func assertBool(t *testing.T, row map[string]interface{}, field string, want bool, ctx string) {
	t.Helper()
	got, ok := row[field].(bool)
	if !ok || got != want {
		t.Fatalf("%s: %s = %v, want %v (row=%v)", ctx, field, row[field], want, row)
	}
}
