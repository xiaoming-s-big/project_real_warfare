package service

import (
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/integration/partner2048"
	"drama-dashboard/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var partner2048Mu sync.Mutex
var partner2048LastRequest time.Time

func Sync2048(day string) error {
	partner2048Mu.Lock()
	defer partner2048Mu.Unlock()
	return sync2048Day(day)
}

func sync2048Day(day string) error {
	date, err := time.ParseInLocation("2006-01-02", day, time.FixedZone("CST", 8*3600))
	if err != nil {
		return fmt.Errorf("invalid 2048 date: %s", day)
	}
	if delay := 6*time.Second - time.Since(partner2048LastRequest); delay > 0 {
		time.Sleep(delay)
	}
	partner2048LastRequest = time.Now()
	endpoint := os.Getenv("PARTNER2048_API_URL")
	if endpoint == "" {
		endpoint = partner2048.DefaultURL
	}
	rows, err := partner2048.Fetch(endpoint, os.Getenv("PARTNER2048_REPORT_TOKEN"), day)
	if err != nil {
		return record2048Failure(date, err)
	}
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		for _, raw := range rows {
			row, err := partner2048.Normalize(raw, day)
			if err != nil {
				return err
			}
			// Comments are current request-window snapshots, not historical daily values.
			// Only yesterday can use this window.
			if day != time.Now().In(time.FixedZone("CST", 8*3600)).AddDate(0, 0, -1).Format("2006-01-02") {
				row["d1_comment_count"] = nil
				row["d7_comment_count"] = nil
			}
			now := time.Now()
			row["created_at"] = now
			row["updated_at"] = now
			updates := make(map[string]interface{})
			for k, v := range row {
				if k != "created_at" {
					updates[k] = v
				}
			}
			// Historical refresh must not erase comments captured on their valid day.
			if day != time.Now().In(time.FixedZone("CST", 8*3600)).AddDate(0, 0, -1).Format("2006-01-02") {
				delete(updates, "d1_comment_count")
				delete(updates, "d7_comment_count")
			}
			if err := tx.Table("drama_stats").Clauses(clause.OnConflict{DoUpdates: clause.Assignments(updates)}).Create(row).Error; err != nil {
				return err
			}
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&models.SyncRecord{Source: "2048", StatDate: date, Status: "success", RowCount: len(rows)}).Error
	})
	if err != nil {
		return record2048Failure(date, err)
	}
	if database.RDB != nil {
		if err := database.RDB.FlushDB(database.Ctx).Err(); err != nil {
			log.Print("2048 cache invalidation failed")
		}
	}
	log.Printf("2048 sync completed: date=%s rows=%d", day, len(rows))
	return nil
}

func record2048Failure(date time.Time, cause error) error {
	err := database.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&models.SyncRecord{Source: "2048", StatDate: date, Status: "failed", LastError: cause.Error()}).Error
	if err != nil {
		return fmt.Errorf("%v; recording failure: %w", cause, err)
	}
	return cause
}

func catchUp2048(refresh bool) error {
	if !partner2048Mu.TryLock() {
		return nil
	}
	defer partner2048Mu.Unlock()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Now().In(loc)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -1)
	start := end
	configured := os.Getenv("PARTNER2048_SYNC_START_DATE")
	if configured == "" {
		var earliest struct{ Date string }
		if err := database.DB.Raw("SELECT COALESCE(DATE_FORMAT(MIN(d), '%Y-%m-%d'), '') AS date FROM (SELECT stat_date AS d FROM drama_stats UNION ALL SELECT stat_date AS d FROM sync_records WHERE source = '2048') dates").Scan(&earliest).Error; err != nil {
			return err
		}
		configured = earliest.Date
	}
	if configured != "" {
		date, err := time.ParseInLocation("2006-01-02", configured, loc)
		if err != nil || date.After(end) {
			return fmt.Errorf("invalid PARTNER2048_SYNC_START_DATE")
		}
		start = date
	}
	var records []models.SyncRecord
	if err := database.DB.Where("source = ? AND stat_date BETWEEN ? AND ? AND status = ?", "2048", start.Format("2006-01-02"), end.Format("2006-01-02"), "success").Find(&records).Error; err != nil {
		return err
	}
	successful := map[string]bool{}
	for _, record := range records {
		successful[record.StatDate.Format("2006-01-02")] = true
	}
	var dates []string
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		if !successful[key] || (refresh && !day.Before(end.AddDate(0, 0, -7))) {
			dates = append(dates, key)
		}
	}
	log.Printf("2048 catch-up: start=%s end=%s pending=%d refresh=%t", start.Format("2006-01-02"), end.Format("2006-01-02"), len(dates), refresh)
	for _, day := range dates {
		// Stop on upstream failures (including 429/503); retry on next hourly run.
		if err := sync2048Day(day); err != nil {
			return fmt.Errorf("date=%s: %w", day, err)
		}
	}
	return nil
}

func run2048(refresh bool) {
	if os.Getenv("PARTNER2048_REPORT_TOKEN") == "" {
		return
	}
	if err := catchUp2048(refresh); err != nil {
		log.Printf("2048 sync failed: %v", err)
	}
}
