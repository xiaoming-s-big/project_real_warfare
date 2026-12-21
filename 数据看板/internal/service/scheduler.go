package service

import (
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/integration/huangya"
	"drama-dashboard/internal/models"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Serialize scheduled and manual requests in the single-backend deployment.
var huangyaSyncMu sync.Mutex

func huangyaURL() string {
	if url := os.Getenv("HUANGYA_API_URL"); url != "" {
		return url
	}
	return "http://jgdj-web-api.qrs1xynf.work"
}

func yesterday() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, -1)
}

func validateSyncDate(value string) (time.Time, error) {
	date, err := time.ParseInLocation("2006-01-02", value, time.Local)
	if err != nil || date.After(yesterday()) {
		return time.Time{}, fmt.Errorf("stat_date must be YYYY-MM-DD and no later than yesterday")
	}
	return date, nil
}

func SyncDataFromHuangya(baseURL string, statDate string) error {
	huangyaSyncMu.Lock()
	defer huangyaSyncMu.Unlock()
	return syncHuangyaDay(baseURL, statDate)
}

func validateItems(items []huangya.StatItem, date string) error {
	for _, item := range items {
		id := fmt.Sprint(item.DramaID)
		if item.StatDate != date || id == "" || id == "<nil>" || item.Platform == "" {
			return fmt.Errorf("invalid response record for %s: missing identity or mismatched date", date)
		}
	}
	return nil
}

func syncHuangyaDay(baseURL, statDate string) error {
	date, err := validateSyncDate(statDate)
	if err != nil {
		return err
	}
	items, err := huangya.NewClient(baseURL).FetchDramaStats(statDate)
	if err == nil {
		err = validateItems(items, statDate)
	}
	if err == nil {
		err = database.DB.Transaction(func(tx *gorm.DB) error {
			if err := huangya.SyncData(tx, items); err != nil {
				return err
			}
			return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&models.SyncRecord{
				Source: "huangya", StatDate: date, Status: "success", RowCount: len(items),
			}).Error
		})
	}
	if err != nil {
		record := models.SyncRecord{Source: "huangya", StatDate: date, Status: "failed", LastError: err.Error()}
		if saveErr := database.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&record).Error; saveErr != nil {
			return fmt.Errorf("sync failed: %v; recording failure: %w", err, saveErr)
		}
		return err
	}
	if database.RDB != nil {
		if err := database.RDB.FlushDB(database.Ctx).Err(); err != nil {
			log.Printf("Sync succeeded but cache invalidation failed: %v", err)
		}
	}
	log.Printf("Huangya sync completed: date=%s rows=%d", statDate, len(items))
	return nil
}

func pendingDates(start, end time.Time, successful map[string]bool, refreshRecent bool) []string {
	var dates []string
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		if !successful[key] || (refreshRecent && !day.Before(end.AddDate(0, 0, -6))) {
			dates = append(dates, key)
		}
	}
	return dates
}

// Include failed records when finding the start so later successes cannot hide gaps.
func catchUpHuangya(refreshRecent bool) error {
	if !huangyaSyncMu.TryLock() {
		log.Print("Huangya sync already running; skipping overlapping catch-up")
		return nil
	}
	defer huangyaSyncMu.Unlock()
	end := yesterday()
	start := end
	if configured := os.Getenv("HUANGYA_SYNC_START_DATE"); configured != "" {
		date, err := validateSyncDate(configured)
		if err != nil {
			return fmt.Errorf("invalid HUANGYA_SYNC_START_DATE: %w", err)
		}
		start = date
	} else {
		var earliest struct{ Date string }
		if err := database.DB.Raw(`SELECT COALESCE(DATE_FORMAT(MIN(d), '%Y-%m-%d'), '') AS date FROM
			(SELECT stat_date AS d FROM drama_stats WHERE platform <> '2048' UNION ALL SELECT stat_date AS d FROM sync_records WHERE source = 'huangya') dates`).Scan(&earliest).Error; err != nil {
			return err
		}
		if earliest.Date != "" {
			date, err := validateSyncDate(earliest.Date)
			if err != nil {
				return err
			}
			start = date
		}
	}
	var records []models.SyncRecord
	if err := database.DB.Where("source = ? AND stat_date >= ? AND stat_date <= ? AND status = ?", "huangya", start.Format("2006-01-02"), end.Format("2006-01-02"), "success").Find(&records).Error; err != nil {
		return err
	}
	successful := make(map[string]bool)
	for _, record := range records {
		successful[record.StatDate.Format("2006-01-02")] = true
	}
	dates := pendingDates(start, end, successful, refreshRecent)
	log.Printf("Huangya catch-up: start=%s end=%s pending=%d", start.Format("2006-01-02"), end.Format("2006-01-02"), len(dates))
	failed := 0
	for _, date := range dates {
		if err := syncHuangyaDay(huangyaURL(), date); err != nil {
			failed++
			log.Printf("Huangya sync failed for %s: %v", date, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d dates failed; will retry hourly", failed)
	}
	return nil
}

func runCatchUp(refreshRecent bool) {
	if err := catchUpHuangya(refreshRecent); err != nil {
		log.Printf("Huangya catch-up failed: %v", err)
	}
}

func StartScheduler() {
	c := cron.New(cron.WithLocation(time.Local))
	if _, err := c.AddFunc("0 3 * * *", func() { run2048(true) }); err != nil {
		log.Fatal(err)
	}
	if _, err := c.AddFunc("35 * * * *", func() { run2048(false) }); err != nil {
		log.Fatal(err)
	}
	// Refresh recent days for late-arriving retention and comment metrics.
	if _, err := c.AddFunc("0 2 * * *", func() { runCatchUp(true) }); err != nil {
		log.Fatal(err)
	}
	if _, err := c.AddFunc("15 * * * *", func() { runCatchUp(false) }); err != nil {
		log.Fatal(err)
	}
	c.Start()
	log.Print("Huangya scheduler: daily refresh at 02:00; retry missing/failed days hourly at :15")
}

func InitStartupSync() { go runCatchUp(true); go run2048(true) }
