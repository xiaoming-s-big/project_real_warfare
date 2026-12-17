package huangya

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"gorm.io/gorm"
)

func parsePercent(v interface{}) float64 {
	if v == nil {
		return 0
	}
	switch val := v.(type) {
	case float64:
		return val
	case string:
		s := strings.TrimSuffix(val, "%")
		f, _ := strconv.ParseFloat(s, 64)
		return f
	default:
		return 0
	}
}

func SyncData(db *gorm.DB, items []StatItem) error {
	var stats []models.DramaStat
	for _, item := range items {
		statDate, _ := time.Parse("2006-01-02", item.StatDate)
		
		// 兼容处理 BuyCount (可能为 string 或 float64)
		buyCount := 0
		switch v := item.BuyCount.(type) {
		case float64:
			buyCount = int(v)
		case string:
			buyCount, _ = strconv.Atoi(v)
		case int:
			buyCount = v
		}

		dramaID := fmt.Sprintf("%v", item.DramaID)
		if dramaID == "" || dramaID == "<nil>" {
			continue // 跳过无效数据
		}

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
