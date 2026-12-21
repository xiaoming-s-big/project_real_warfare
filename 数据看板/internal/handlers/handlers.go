package handlers

import (
	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"drama-dashboard/internal/service"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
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

// Scope statistics to the same platforms/search as the ranking, or one platform/drama pair.
func analysisScope(c *gin.Context, query *gorm.DB) *gorm.DB {
	query = authorizedData(c, query)
	if recordID := c.Query("record_id"); recordID != "" {
		query = query.Where("id = ?", recordID)
	}
	if platforms, present := c.GetQuery("platforms"); present {
		if platforms == "" {
			query = query.Where("1 = 0")
		} else {
			query = query.Where("platform IN ?", strings.Split(platforms, ","))
		}
	}
	if platform := c.Query("platform"); platform != "" {
		query = query.Where("platform = ?", platform)
	}
	if term := strings.ToLower(strings.TrimSpace(c.Query("q"))); term != "" {
		query = query.Where("LOCATE(?, LOWER(drama_name)) > 0 OR LOCATE(?, LOWER(drama_id)) > 0", term, term)
	}
	return query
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
		RecommendConvertRate float64 `json:"recommend_convert_rate"`
		JumpRate             float64 `json:"jump_rate"`
		AvgWatchSecond       float64 `json:"avg_watch_second"`
	}

	query := analysisScope(c, database.DB.Table("drama_stats"))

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

	query.Select("COALESCE(SUM(play_count), 0) as play_count, COALESCE(SUM(uv), 0) as uv, COALESCE(SUM(follow_count), 0) as follow_count, COALESCE(AVG(complete_rate), 0) as complete_rate, COALESCE(AVG(d1_retention_rate), 0) as d1_retention_rate, COALESCE(AVG(d7_retention_rate), 0) as d7_retention_rate, COALESCE(SUM(buy_count), 0) as buy_count, COALESCE(SUM(d1_comment_count), 0) as d1_comment_count, COALESCE(SUM(d7_comment_count), 0) as d7_comment_count, COALESCE(AVG(recommend_convert_rate), 0) as recommend_convert_rate, COALESCE(AVG(jump_rate), 0) as jump_rate, COALESCE(AVG(avg_watch_second), 0) as avg_watch_second").
		Scan(&summary)

	JSONRes(c, 200, "success", summary)
}

func GetTrend(c *gin.Context) {
	dramaID := c.Query("drama_id")
	startDate, endDate := ValidateDateRange(c.Query("start_date"), c.Query("end_date"))
	daysStr := c.DefaultQuery("days", "30")

	user := currentUser(c)
	cacheKey := fmt.Sprintf("dashboard:trend:v4:%d:%d:%s", user.ID, user.Version, c.Request.URL.RawQuery)
	if val, err := database.RDB.Get(database.Ctx, cacheKey).Result(); err == nil {
		var cachedData interface{}
		if err := json.Unmarshal([]byte(val), &cachedData); err == nil {
			JSONRes(c, 200, "success (cached)", cachedData)
			return
		}
	}

	query := analysisScope(c, database.DB.Model(&models.DramaStat{}))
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
		D1CommentCount       int64     `json:"d1_comment_count"`
		D7CommentCount       int64     `json:"d7_comment_count"`
	}
	finalResults := []TrendItem{}
	query.Select("stat_date, SUM(play_count) as play_count, SUM(uv) as uv, AVG(complete_rate) as complete_rate, AVG(d1_retention_rate) as d1_retention_rate, AVG(recommend_convert_rate) as recommend_convert_rate, SUM(buy_count) as buy_count, SUM(d1_comment_count) as d1_comment_count, SUM(d7_comment_count) as d7_comment_count").
		Group("stat_date").
		Order("stat_date asc").
		Scan(&finalResults)

	cacheVal, _ := json.Marshal(finalResults)
	database.RDB.Set(database.Ctx, cacheKey, cacheVal, 300*time.Second)
	JSONRes(c, 200, "success", finalResults)
}

func GetDramaList(c *gin.Context) {
	startDate, endDate := ValidateDateRange(c.Query("start_date"), c.Query("end_date"))
	type DramaListItem struct {
		models.DramaStat
		PlatformName string `json:"platform_name" gorm:"-"`
	}
	list := []DramaListItem{}
	// One database record per row: do not aggregate across dates or platforms.
	query := authorizedData(c, database.DB.Table("drama_stats"))
	if startDate != "" {
		query = query.Where("stat_date >= ?", startDate)
	}
	if endDate != "" {
		query = query.Where("stat_date <= ?", endDate)
	}
	if err := query.Order("play_count DESC, stat_date DESC, id DESC").Find(&list).Error; err != nil {
		JSONRes(c, 500, "Failed to fetch drama list: "+err.Error(), nil)
		return
	}
	for i := range list {
		list[i].PlatformName = models.PlatformName(list[i].Platform)
	}
	JSONRes(c, 200, "success", list)
}
func GetDramaDetail(c *gin.Context) {
	id := c.Param("id")
	stats := []models.DramaStat{}
	authorizedData(c, database.DB).Where("drama_id = ?", id).Order("stat_date asc").Find(&stats)
	if len(stats) == 0 {
		JSONRes(c, 404, "drama not found", nil)
		return
	}
	JSONRes(c, 200, "success", stats)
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
