package huangya

import (
	"strconv"
	"strings"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"gorm.io/gorm"
)

func parsePercent(s *string) float64 {
	if s == nil || *s == "" {
		return 0
	}
	val := strings.TrimSuffix(*s, "%")
	f, _ := strconv.ParseFloat(val, 64)
	return f
}

func SyncData(db *gorm.DB, items []StatItem) error {
	var stats []models.DramaStat
	for _, item := range items {
		statDate, _ := time.Parse("2006-01-02", item.StatDate)
		buyCount, _ := strconv.Atoi(item.BuyCount)
		dramaID := strconv.Itoa(item.DramaID)

		stats = append(stats, models.DramaStat{
			Platform:             item.Platform,
			DramaID:              dramaID,
			DramaName:            item.DramaName,
			StatDate:             statDate,
			PlayCount:            item.PlayCount,
			UV:                   item.UV,
			FollowCount:          item.FollowCount,
			AvgWatchSecond:       item.AvgWatchSecond,
			CompleteRate:         parsePercent(item.CompleteRate),
			JumpRate:             parsePercent(item.JumpRate),
			D1RetentionRate:      parsePercent(item.D1RetentionRate),
			D7RetentionRate:      parsePercent(item.D7RetentionRate),
			RecommendConvertRate: parsePercent(item.RecommendConvertRate),
				BuyCount:             buyCount,
				D1CommentCount:       item.D1CommentCount,
			D7CommentCount:       item.D7CommentCount,
		})
	}

	return db.Transaction(func(tx *gorm.DB) error {
		return database.SaveDramaStats(tx, stats)
	})
}
