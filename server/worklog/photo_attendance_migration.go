package worklog

import (
	"encoding/json"
	"fmt"
	"sort"

	"gorm.io/gorm"
)

type photoDuplicateGroup struct {
	UserID    uint
	TeamID    uint
	Date      string
	Slot      string
	ProjectID uint
}

func dedupePhotoAttendanceSessions(db *gorm.DB) error {
	var groups []photoDuplicateGroup
	if err := db.Table("photo_attendance_sessions").
		Select("user_id, COALESCE(team_id, 0) AS team_id, date, slot, COALESCE(project_id, 0) AS project_id").
		Where("status = ?", PhotoAttendanceConfirmed).
		Group("user_id, COALESCE(team_id, 0), date, slot, COALESCE(project_id, 0)").
		Having("COUNT(*) > 1").Scan(&groups).Error; err != nil {
		return err
	}
	for _, g := range groups {
		q := db.Where("user_id = ? AND date = ? AND slot = ? AND status = ?", g.UserID, g.Date, g.Slot, PhotoAttendanceConfirmed)
		if g.TeamID == 0 {
			q = q.Where("team_id IS NULL")
		} else {
			q = q.Where("team_id = ?", g.TeamID)
		}
		if g.ProjectID == 0 {
			q = q.Where("project_id IS NULL")
		} else {
			q = q.Where("project_id = ?", g.ProjectID)
		}
		var sessions []PhotoAttendanceSession
		if err := q.Order("id ASC").Find(&sessions).Error; err != nil {
			return err
		}
		if len(sessions) < 2 {
			continue
		}
		canonical := sessions[len(sessions)-1]
		union := map[uint]bool{}
		for _, s := range sessions {
			var ids []uint
			if err := json.Unmarshal([]byte(s.WorkerIDs), &ids); err != nil {
				return fmt.Errorf("拍照场次 %d 工人名单损坏: %w", s.ID, err)
			}
			for _, id := range ids {
				union[id] = true
			}
			var entryWorkerIDs []uint
			if err := db.Model(&PhotoAttendanceEntry{}).Where("session_id = ? AND status = ?", s.ID, PhotoAttendanceConfirmed).Pluck("worker_id", &entryWorkerIDs).Error; err != nil {
				return err
			}
			for _, id := range entryWorkerIDs {
				union[id] = true
			}
		}
		for id := range union {
			var count int64
			if err := db.Model(&PhotoAttendanceEntry{}).Where("session_id = ? AND worker_id = ?", canonical.ID, id).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				entry := PhotoAttendanceEntry{UserID: canonical.UserID, TeamID: canonical.TeamID, SessionID: canonical.ID, WorkerID: id, ProjectID: canonical.ProjectID, Date: canonical.Date, Slot: canonical.Slot, Status: PhotoAttendanceConfirmed}
				if err := db.Create(&entry).Error; err != nil {
					return err
				}
			}
		}
		ids := make([]uint, 0, len(union))
		for id := range union {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		raw, _ := json.Marshal(ids)
		if err := db.Model(&canonical).Update("worker_ids", string(raw)).Error; err != nil {
			return err
		}
		for _, s := range sessions[:len(sessions)-1] {
			if err := db.Model(&PhotoAttendanceEntry{}).Where("session_id = ?", s.ID).Update("status", PhotoAttendanceRevoked).Error; err != nil {
				return err
			}
			if err := db.Model(&PhotoAttendanceSession{}).Where("id = ?", s.ID).Update("status", PhotoAttendanceRevoked).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
