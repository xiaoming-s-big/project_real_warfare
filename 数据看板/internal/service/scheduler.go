package service

import (
	"log"
	"os"
	"time"

	"github.com/robfig/cron/v3"
)

// StartScheduler 启动定时任务
func StartScheduler() {
	// 创建 cron 实例 (使用本地时区)
	c := cron.New(cron.WithLocation(time.Local))

	// 1. 每天凌晨 02:00 自动拉取昨天的数据
	// 表达式: 秒 分 时 日 月 周
	_, err := c.AddFunc("0 2 * * *", func() {
		yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		log.Printf("⏰ Scheduled task triggered: Pulling data for %s at 02:00", yesterday)
		
		baseURL := os.Getenv("HUANGYA_API_URL")
		if baseURL == "" {
			baseURL = "http://jgdj-web-api.qrs1xynf.work"
		}

		if err := SyncDataFromHuangya(baseURL, yesterday); err != nil {
			log.Printf("❌ Scheduled sync failed for %s: %v", yesterday, err)
		} else {
			log.Printf("✅ Scheduled sync completed for %s", yesterday)
		}
	})

	if err != nil {
		log.Fatalf("Error starting scheduler: %v", err)
	}

	c.Start()
	log.Println("🚀 Scheduler started: Daily sync at 02:00")
}

// InitStartupSync 系统启动时自动拉取昨天的数据
func InitStartupSync() {
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	log.Printf("🔄 Startup sync triggered: Checking data for %s", yesterday)

	baseURL := os.Getenv("HUANGYA_API_URL")
	if baseURL == "" {
		baseURL = "http://jgdj-web-api.qrs1xynf.work"
	}

	// 异步执行，不阻塞主程序启动
	go func() {
		// 稍微延迟一下，确保数据库连接已完全稳定
		time.Sleep(5 * time.Second)
		if err := SyncDataFromHuangya(baseURL, yesterday); err != nil {
			log.Printf("❌ Startup sync failed for %s: %v", yesterday, err)
		} else {
			log.Printf("✅ Startup sync completed for %s", yesterday)
		}
	}()
}
