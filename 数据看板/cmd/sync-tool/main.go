package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"drama-dashboard/internal/integration/huangya"
	"drama-dashboard/internal/models"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func main() {
	// 1. 初始化本地数据库连接
	// 注意：这里读取环境变量，确保你在 Docker 环境或已设置本地环境变量
	dsn := os.Getenv("DSN")
	if dsn == "" {
		// 默认本地 Docker 映射端口
		dsn = "root:admin_root_123@tcp(localhost:3308)/short_drama?charset=utf8mb4&parseTime=True&loc=Local"
	}

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to local DB: %v", err)
	}
	fmt.Println("Connected to local database.")

	// 自动迁移，确保表结构包含 platform 等新字段，并添加表注释
	db.Set("gorm:table_options", "COMMENT='短剧每日业务统计明细表'").AutoMigrate(&models.DramaStat{})
	db.Set("gorm:table_options", "COMMENT='短剧基础信息表'").AutoMigrate(&models.Drama{})
	fmt.Println("Database schema migrated with comments.")

	// 2. 初始化接入客户端
	// 这里需要替换为真实的对方后台域名
	baseURL := os.Getenv("HUANGYA_API_URL")
	if baseURL == "" {
		baseURL = "http://jgdj-web-api.qrs1xynf.work" 
	}
	client := huangya.NewClient(baseURL)

	// 3. 执行同步（拉取昨天的数据）
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	fmt.Printf("Starting sync for date: %s\n", yesterday)

	items, err := client.FetchDramaStats(yesterday)
	if err != nil {
		// 如果是网络问题或域名不对，这里会报错
		log.Fatalf("Fetch failed: %v", err)
	}

	fmt.Printf("Fetched %d records from API.\n", len(items))

	// 4. 入库
	err = huangya.SyncData(db, items)
	if err != nil {
		log.Fatalf("Sync to DB failed: %v", err)
	}

	fmt.Println("✅ Sync completed successfully!")
}
