package main

import (
	"fmt"
	"os"

	"drama-dashboard/internal/config"
	"drama-dashboard/internal/database"
	"drama-dashboard/internal/handlers"
	"drama-dashboard/internal/service"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.LoadConfig()

	// 初始化数据库与 Redis
	database.InitDB(cfg.DSN)
	database.InitRedis(cfg.RedisAddr, cfg.RedisPass)
	
	// 异步执行初始同步
	go service.SyncDataFromCSV(cfg.CSVPath)

	if cfg.ExtDB.Enabled && cfg.ExtDB.DSN != "" {
		go func() {
			if err := service.SyncDataFromExternal(cfg.ExtDB.DSN); err != nil {
				fmt.Printf("Background external sync failed: %v\n", err)
			}
		}()
	}

	if cfg.Kafka.Enabled {
		go service.StartKafkaConsumer(cfg.Kafka.Brokers, cfg.Kafka.Topic, cfg.Kafka.GroupID)
	}

	// Gin 设置
	gin.SetMode(os.Getenv("GIN_MODE"))
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.DebugMode)
	}

	r := gin.Default()
	r.Use(cors.Default())

	// 路由注册
	api := r.Group("/api")
	{
		api.GET("/summary", handlers.GetSummary)
		api.GET("/trend", handlers.GetTrend)
		api.GET("/dramas", handlers.GetDramaList)
		api.GET("/drama/:id", handlers.GetDramaDetail)
		api.POST("/sync", handlers.SyncTrigger)
		api.POST("/deduplicate", handlers.Deduplicate)
		api.POST("/upload", handlers.UploadCSV)
		api.POST("/external-sync", handlers.ExternalSyncTrigger)
		api.POST("/huangya-sync", handlers.HuangyaSyncTrigger)
	}

	// 静态文件服务 (仅作为备用，主要由 Nginx 处理)
	r.StaticFile("/health", "./public/index.html") // 随便给个非冲突路径
	r.NoRoute(func(c *gin.Context) {
		c.File("./public/index.html")
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	fmt.Printf("Short-V Analytics Server starting on port %s\n", port)
	r.Run(":" + port)
}
