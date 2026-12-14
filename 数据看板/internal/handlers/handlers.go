package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"drama-dashboard/internal/config"
	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"drama-dashboard/internal/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Response struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data interface{} `json:"data"`
}

func JSONRes(c *gin.Context, code int, msg string, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code: code,
		Msg:  msg,
		Data: data,
	})
}

func ValidateDateRange(start, end string) (string, string) {
	if start == "" || end == "" {
		return start, end
	}
	if start > end {
		return end, start
	}
	return start, end
}

func GetSummary(c *gin.Context) {
	dramaID := c.Query("drama_id")
	startDate, endDate := ValidateDateRange(c.Query("start_date"), c.Query("end_date"))

	// 临时禁用缓存，确保直接读取数据库
	/*
	cacheKey := fmt.Sprintf("dashboard:summary:%s:%s:%s", dramaID, startDate, endDate)
	if c.Query("refresh") != "true" {
		if val, err := database.RDB.Get(database.Ctx, cacheKey).Result(); err == nil {
			var cachedData interface{}
			if err := json.Unmarshal([]byte(val), &cachedData); err == nil {
				JSONRes(c, 200, "success (cached)", cachedData)
				return
			}
		}
	}
	*/

	var summary struct {
		PlayCount            int64   `json:"play_count"`
		UV                   int64   `json:"uv"`
		FollowCount          int64   `json:"follow_count"`
		CompleteRate         float64 `json:"complete_rate"`
		D1RetentionRate      float64 `json:"d1_retention_rate"`
		D7RetentionRate      float64 `json:"d7_retention_rate"`
		BuyCount             int64   `json:"buy_count"`
		D1CommentCount       int64   `json:"d1_comment_count"`
		D7CommentCount       int64   `json:"d7_comment_count"`
	}

	query := database.DB.Table("drama_stats")

	if startDate != "" || endDate != "" {
		if startDate != "" {
			query = query.Where("stat_date >= ?", startDate)
		}
		if endDate != "" {
			query = query.Where("stat_date <= ?", endDate)
		}
	}

	if dramaID != "" {
		query = query.Where("drama_id = ?", dramaID)
	}

	query.Select("SUM(play_count) as play_count, SUM(uv) as uv, SUM(follow_count) as follow_count, AVG(complete_rate) as complete_rate, AVG(d1_retention_rate) as d1_retention_rate, AVG(d7_retention_rate) as d7_retention_rate, SUM(buy_count) as buy_count, SUM(d1_comment_count) as d1_comment_count, SUM(d7_comment_count) as d7_comment_count").
		Scan(&summary)

	JSONRes(c, 200, "success", summary)
}

func GetTrend(c *gin.Context) {
	dramaID := c.Query("drama_id")
	startDate, endDate := ValidateDateRange(c.Query("start_date"), c.Query("end_date"))
	daysStr := c.DefaultQuery("days", "30")

	cacheKey := fmt.Sprintf("dashboard:trend:%s:%s:%s:%s", dramaID, startDate, endDate, daysStr)
	if val, err := database.RDB.Get(database.Ctx, cacheKey).Result(); err == nil {
		var cachedData interface{}
		if err := json.Unmarshal([]byte(val), &cachedData); err == nil {
			JSONRes(c, 200, "success (cached)", cachedData)
			return
		}
	}

	query := database.DB.Model(&models.DramaStat{})
	if dramaID != "" {
		query = query.Where("drama_id = ?", dramaID)
	}

	if startDate != "" || endDate != "" {
		if startDate != "" {
			query = query.Where("stat_date >= ?", startDate)
		}
		if endDate != "" {
			query = query.Where("stat_date <= ?", endDate)
		}
	} else {
		days, _ := strconv.Atoi(daysStr)
		if days > 0 {
			startTime := time.Now().AddDate(0, 0, -days).Truncate(24 * time.Hour)
			query = query.Where("stat_date >= ?", startTime)
		}
	}

	type TrendItem struct {
		StatDate             time.Time `json:"stat_date"`
		PlayCount            int64     `json:"play_count"`
		UV                   int64     `json:"uv"`
		CompleteRate         float64   `json:"complete_rate"`
		D1RetentionRate      float64   `json:"d1_retention_rate"`
		RecommendConvertRate float64   `json:"recommend_convert_rate"`
		BuyCount             int64     `json:"buy_count"`
	}
	finalResults := []TrendItem{}
	query.Select("stat_date, SUM(play_count) as play_count, SUM(uv) as uv, AVG(complete_rate) as complete_rate, AVG(d1_retention_rate) as d1_retention_rate, AVG(recommend_convert_rate) as recommend_convert_rate, SUM(buy_count) as buy_count").
		Group("stat_date").
		Order("stat_date asc").
		Scan(&finalResults)

	cacheVal, _ := json.Marshal(finalResults)
	database.RDB.Set(database.Ctx, cacheKey, cacheVal, 300*time.Second)
	JSONRes(c, 200, "success", finalResults)
}

func GetDramaList(c *gin.Context) {
	startDate, endDate := ValidateDateRange(c.Query("start_date"), c.Query("end_date"))

	// 临时禁用缓存
	/*
	cacheKey := fmt.Sprintf("dashboard:list:%s:%s", startDate, endDate)
	if val, err := database.RDB.Get(database.Ctx, cacheKey).Result(); err == nil {
		var cachedData interface{}
		if err := json.Unmarshal([]byte(val), &cachedData); err == nil {
			JSONRes(c, 200, "success (cached)", cachedData)
			return
		}
	}
	*/

	type DramaListItem struct {
		ID                   uint    `json:"id"`
		Platform             string  `json:"platform"`
		DramaID              string  `json:"drama_id"`
		DramaName            string  `json:"drama_name"`
		PlayCount            int64   `json:"play_count"`
		D1CommentCount       int64   `json:"d1_comment_count"`
		D7CommentCount       int64   `json:"d7_comment_count"`
		FollowCount          int64   `json:"follow_count"`
		AvgWatchSecond       float64 `json:"avg_watch_second"`
		CompleteRate         float64 `json:"complete_rate"`
		JumpRate             float64 `json:"jump_rate"`
		D1RetentionRate      float64 `json:"d1_retention_rate"`
		D7RetentionRate      float64 `json:"d7_retention_rate"`
		RecommendConvertRate float64 `json:"recommend_convert_rate"`
		BuyCount             int64   `json:"buy_count"`
		UV                   int64   `json:"uv"`
		StatDate             string  `json:"stat_date"`
	}

	list := []DramaListItem{}
	query := database.DB.Table("drama_stats").
		Select(`
			MAX(id) as id,
			platform,
			drama_id, 
			MAX(drama_name) as drama_name, 
			SUM(play_count) as play_count, 
			SUM(d1_comment_count) as d1_comment_count,
			SUM(d7_comment_count) as d7_comment_count,
			SUM(follow_count) as follow_count,
			AVG(avg_watch_second) as avg_watch_second,
			AVG(complete_rate) as complete_rate, 
			AVG(jump_rate) as jump_rate,
			AVG(d1_retention_rate) as d1_retention_rate, 
			AVG(d7_retention_rate) as d7_retention_rate, 
			AVG(recommend_convert_rate) as recommend_convert_rate, 
			SUM(buy_count) as buy_count,
			SUM(uv) as uv,
			MAX(stat_date) as stat_date
		`)

	if startDate != "" || endDate != "" {
		if startDate != "" {
			query = query.Where("stat_date >= ?", startDate)
		}
		if endDate != "" {
			query = query.Where("stat_date <= ?", endDate)
		}
	}

	err := query.Group("platform, drama_id").
		Order("SUM(play_count) DESC").
		Scan(&list).Error

	if err != nil {
		JSONRes(c, 500, "Failed to fetch drama list: "+err.Error(), nil)
		return
	}

	JSONRes(c, 200, "success", list)
}

func GetDramaDetail(c *gin.Context) {
	id := c.Param("id")
	stats := []models.DramaStat{}
	database.DB.Where("drama_id = ?", id).Order("stat_date asc").Find(&stats)
	if len(stats) == 0 {
		JSONRes(c, 404, "drama not found", nil)
		return
	}
	JSONRes(c, 200, "success", stats)
}

func SyncTrigger(c *gin.Context) {
	cfg := config.LoadConfig()
	service.SyncDataFromCSV(cfg.CSVPath)
	JSONRes(c, 200, "Sync triggered successfully", nil)
}

func Deduplicate(c *gin.Context) {
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`
			DELETE FROM drama_stats 
			WHERE id NOT IN (
				SELECT max_id FROM (
					SELECT MAX(id) as max_id 
					FROM drama_stats 
					GROUP BY platform, drama_id, stat_date
				) as t
			)`).Error
	})
	
	if err != nil {
		JSONRes(c, 500, "Deduplication failed: "+err.Error(), nil)
		return
	}
	database.RDB.FlushDB(database.Ctx)
	JSONRes(c, 200, "Database deduplicated successfully", nil)
}

func UploadCSV(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		JSONRes(c, 400, "No file uploaded", nil)
		return
	}
	
	dst := "/tmp/" + file.Filename
	if err := c.SaveUploadedFile(file, dst); err != nil {
		JSONRes(c, 500, "Failed to save file", nil)
		return
	}
	
	service.SyncDataFromCSV(dst)
	os.Remove(dst)
	JSONRes(c, 200, "File uploaded and synced successfully", nil)
}

func ExternalSyncTrigger(c *gin.Context) {
	cfg := config.LoadConfig()
	if !cfg.ExtDB.Enabled || cfg.ExtDB.DSN == "" {
		JSONRes(c, 400, "External DB not configured or disabled", nil)
		return
	}
	if err := service.SyncDataFromExternal(cfg.ExtDB.DSN); err != nil {
		JSONRes(c, 500, "External sync failed: "+err.Error(), nil)
		return
	}
	database.RDB.FlushDB(database.Ctx)
	JSONRes(c, 200, "External data synced successfully", nil)
}

func HuangyaSyncTrigger(c *gin.Context) {
	statDate := c.Query("stat_date")
	if statDate == "" {
		statDate = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	}
	
	baseURL := os.Getenv("HUANGYA_API_URL")
	if baseURL == "" {
		baseURL = "http://jgdj-web-api.qrs1xynf.work"
	}
	
	if err := service.SyncDataFromHuangya(baseURL, statDate); err != nil {
		JSONRes(c, 500, "Huangya sync failed: "+err.Error(), nil)
		return
	}
	
	database.RDB.FlushDB(database.Ctx)
	JSONRes(c, 200, fmt.Sprintf("Huangya data for %s synced successfully", statDate), nil)
}
