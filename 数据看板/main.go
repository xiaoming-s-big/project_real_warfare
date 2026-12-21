package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strings"

	"drama-dashboard/internal/config"
	"drama-dashboard/internal/database"
	"drama-dashboard/internal/handlers"
	"drama-dashboard/internal/service"
	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.LoadConfig()

	// 初始化数据库与 Redis
	database.InitDB(cfg.DSN)
	if len(os.Args) > 1 && os.Args[1] == "import-external" {
		if len(os.Args) != 5 {
			log.Fatal("Usage: shortdrama import-external SOURCE MASTER.csv COMMENTS.csv")
		}
		batch, err := service.ImportExternal(database.DB, os.Args[2], os.Args[3], os.Args[4])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("External import complete: batch=%d dramas=%d comments=%d\n", batch.ID, batch.DramaCount, batch.CommentCount)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "sync-2048" {
		if len(os.Args) != 3 {
			log.Fatal("Usage: shortdrama sync-2048 YYYY-MM-DD")
		}
		database.InitRedis(cfg.RedisAddr, cfg.RedisPass)
		if err := service.Sync2048(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "reset-admin-password" {
		password, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			log.Fatal("Read new password from stdin failed")
		}
		if err := handlers.RecoverAdmin(strings.TrimRight(password, "\r\n")); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Admin password reset; all admin sessions revoked. Change password on next login.")
		return
	}
	if err := handlers.BootstrapAdmin(); err != nil {
		log.Fatal(err)
	}
	database.InitRedis(cfg.RedisAddr, cfg.RedisPass)

	// 启动定时任务与系统启动自拉取 (黄芽接口)
	service.StartScheduler()
	service.InitStartupSync()

	if cfg.Kafka.Enabled {
		go service.StartKafkaConsumer(cfg.Kafka.Brokers, cfg.Kafka.Topic, cfg.Kafka.GroupID)
	}

	// Gin 设置
	gin.SetMode(os.Getenv("GIN_MODE"))
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.DebugMode)
	}

	r := gin.Default()
	r.SetTrustedProxies(nil)
	r.Use(handlers.MutationGuard())
	r.POST("/api/auth/login", handlers.Login)

	// 路由注册
	api := r.Group("/api", handlers.RequireLogin())
	{
		api.GET("/health", func(c *gin.Context) {
			var count int64
			handlers.AuthorizedHealthCount(c, &count)
			c.JSON(200, gin.H{
				"status":       "ok",
				"db_connected": database.DB != nil,
				"row_count":    count,
			})
		})
		api.GET("/summary", handlers.GetSummary)
		api.GET("/trend", handlers.GetTrend)
		api.GET("/dramas", handlers.GetDramaList)
		api.GET("/export/fields", handlers.ExportFields)
		api.GET("/export/drama-stats", handlers.ExportDramaStats)
		api.GET("/drama/:id", handlers.GetDramaDetail)
		external := api.Group("/external", handlers.RequireAdmin())
		external.GET("/batches", handlers.ExternalBatches)
		external.GET("/dramas", handlers.ExternalDramas)
		external.GET("/comments", handlers.ExternalComments)
		api.GET("/auth/me", handlers.Me)
		api.POST("/auth/logout", handlers.Logout)
		api.POST("/auth/password", handlers.ChangePassword)
		admin := api.Group("/admin", handlers.RequireAdmin())
		admin.GET("/platforms", handlers.PlatformCatalog)
		admin.GET("/users", handlers.ListUsers)
		admin.POST("/users", handlers.CreateUser)
		admin.PUT("/users/:id", handlers.UpdateUser)
		admin.DELETE("/users/:id", handlers.DeleteUser)
		admin.POST("/users/:id/password", handlers.ResetPassword)
		api.POST("/huangya-sync", handlers.RequireAdmin(), handlers.HuangyaSyncTrigger)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	fmt.Printf("Short-V Analytics Server starting on port %s\n", port)
	r.Run(":" + port)
}
