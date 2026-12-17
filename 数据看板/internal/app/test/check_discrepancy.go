package main

import (
	"fmt"
	"log"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func main() {
	dsn := "root:admin_root_123@tcp(localhost:3308)/short_drama?charset=utf8mb4&parseTime=True&loc=Local"
	
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to local DB: %v", err)
	}

	// 1. 检查是否有跨日期数据
	var count int64
	db.Table("drama_stats").Select("COUNT(DISTINCT stat_date)").Scan(&count)
	fmt.Printf("Number of distinct dates in drama_stats: %d\n", count)

	var dates []string
	db.Table("drama_stats").Select("DISTINCT stat_date").Order("stat_date desc").Scan(&dates)
	fmt.Printf("Dates: %v\n", dates)

	// 2. 模拟后端 getSummary 逻辑 (无日期参数时)
	var summaryLatest struct {
		TotalPlays int64
	}
	db.Table("drama_stats").
		Where("(drama_id, stat_date) IN (SELECT drama_id, MAX(stat_date) FROM drama_stats GROUP BY drama_id)").
		Select("SUM(play_count) as total_plays").
		Scan(&summaryLatest)
	
	// 3. 真正的全量历史汇总
	var summaryTotal struct {
		TotalPlays int64
	}
	db.Table("drama_stats").
		Select("SUM(play_count) as total_plays").
		Scan(&summaryTotal)

	fmt.Printf("Latest Day Total Plays: %d\n", summaryLatest.TotalPlays)
	fmt.Printf("All Time Total Plays:   %d\n", summaryTotal.TotalPlays)

	if summaryLatest.TotalPlays != summaryTotal.TotalPlays {
		fmt.Println("!!! DATA DISCREPANCY DETECTED between 'Latest' logic and 'All Time' logic.")
	}
}
