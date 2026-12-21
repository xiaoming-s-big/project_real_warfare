package database

import (
	"context"
	"fmt"
	"log"

	"drama-dashboard/internal/models"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	DB  *gorm.DB
	RDB *redis.Client
	Ctx = context.Background()
)

func InitDB(dsn string) {
	var err error
	DB, err = gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to MySQL (%s): %v", dsn, err)
	}
	// 自动迁移，确保 CreatedAt/UpdatedAt 字段被创建
	// Upgrade the existing shared table without losing Huangya completion records.
	if DB.Migrator().HasTable(&models.SyncRecord{}) && !DB.Migrator().HasColumn(&models.SyncRecord{}, "source") {
		if err := DB.Exec("ALTER TABLE sync_records ADD COLUMN source varchar(32) NOT NULL DEFAULT 'huangya', DROP PRIMARY KEY, ADD PRIMARY KEY (source, stat_date)").Error; err != nil {
			log.Fatalf("Sync record source migration failed: %v", err)
		}
	}
	if err := DB.AutoMigrate(&models.Drama{}, &models.DramaStat{}, &models.SyncRecord{}, &models.User{}, &models.LoginSession{}, &models.ExternalBatch{}, &models.ExternalDrama{}, &models.ExternalComment{}); err != nil {
		log.Fatalf("Database migration failed: %v", err)
	}
	fmt.Println("Database connected and migrated.")
}

func InitRedis(addr, pass string) {
	RDB = redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: pass,
	})
	if err := RDB.Ping(Ctx).Err(); err != nil {
		log.Printf("Warning: Redis not connected at %s: %v", addr, err)
	} else {
		fmt.Printf("Redis connected at %s\n", addr)
	}
}

// SaveDramaStats 通用的持久化逻辑：利用唯一索引实现 Upsert (存在即更新，不存在即插入)
// 这样可以保留 ID 和 CreatedAt (首次拉取时间)，并自动更新 UpdatedAt (最后更新时间)
func SaveDramaStats(tx *gorm.DB, stats []models.DramaStat) error {
	if len(stats) == 0 {
		return nil
	}

	for _, s := range stats {
		// 1. 同步 Drama 基础信息 (存在则更新 Name，不存在则创建)
		drama := models.Drama{ID: s.DramaID}
		if s.DramaName != "" {
			if err := tx.Where(models.Drama{ID: s.DramaID}).Assign(models.Drama{Name: s.DramaName}).FirstOrCreate(&drama).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Where(models.Drama{ID: s.DramaID}).FirstOrCreate(&drama).Error; err != nil {
				return err
			}
		}

		// 2. 执行 Upsert 操作：基于 (platform, drama_id, stat_date) 唯一索引进行冲突处理
		// 如果冲突（已存在），则更新除了 ID 和 CreatedAt 以外的所有指标字段
		err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "platform"}, {Name: "drama_id"}, {Name: "stat_date"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"drama_name", "play_count", "d1_comment_count", "d7_comment_count",
				"follow_count", "avg_watch_second", "complete_rate", "jump_rate",
				"d1_retention_rate", "d7_retention_rate", "recommend_convert_rate",
				"buy_count", "uv", "updated_at",
			}),
		}).Create(&s).Error

		if err != nil {
			return err
		}
	}

	return nil
}
