package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// --- Models ---

type Drama struct {
	ID        string    `gorm:"primaryKey;type:varchar(50)" json:"id"`
	Name      string    `gorm:"type:varchar(255);index" json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type DramaStat struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	DramaID        string    `gorm:"type:varchar(50);index:idx_drama_date" json:"drama_id"`
	StatDate       time.Time `gorm:"type:date;index:idx_drama_date" json:"stat_date"`
	Plays          int       `json:"plays"`
	UV             int       `json:"uv"`
	Followers      int       `json:"followers"`
	AvgWatchTime   float64   `json:"avg_watch_time"`
	CompletionRate float64   `json:"completion_rate"`
	BounceRate     float64   `json:"bounce_rate"`
	D1Retention    float64   `json:"d1_retention"`
	D7Retention    float64   `json:"d7_retention"`
	ConvRate       float64   `json:"conv_rate"`
}

// --- Global Variables ---

var (
	db  *gorm.DB
	rdb *redis.Client
	ctx = context.Background()
)

// --- Configuration ---

type Config struct {
	DSN       string
	RedisAddr string
	RedisPass string
	CSVPath   string
}

func loadConfig() Config {
	// 复用 XT 项目的环境变量命名规范
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "3306")
	dbUser := getEnv("DB_USER", "root")
	dbPass := getEnv("DB_PASSWORD", "admin_root_123")
	dbName := getEnv("DB_NAME", "short_drama")

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		dbUser, dbPass, dbHost, dbPort, dbName)

	redisHost := getEnv("REDIS_HOST", "localhost")
	redisPort := getEnv("REDIS_PORT", "6379")
	redisPass := getEnv("REDIS_PASSWORD", "redis_pass_456")

	return Config{
		DSN:       dsn,
		RedisAddr: fmt.Sprintf("%s:%s", redisHost, redisPort),
		RedisPass: redisPass,
		CSVPath:   getEnv("CSV_PATH", "/app/data/drama-stats.csv"),
	}
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

const RedisKeySummary = "dashboard:summary"

// --- Response Wrapper ---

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

// --- Initialization ---

func initDB(dsn string) {
	var err error
	db, err = gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to MySQL (%s): %v", dsn, err)
	}
	db.AutoMigrate(&Drama{}, &DramaStat{})
	fmt.Println("Database connected and migrated.")
}

func initRedis(addr, pass string) {
	rdb = redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: pass,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Printf("Warning: Redis not connected at %s: %v", addr, err)
	} else {
		fmt.Printf("Redis connected at %s\n", addr)
	}
}

func parsePercent(s string) float64 {
	s = strings.TrimSuffix(s, "%")
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func syncDataFromCSV(csvPath string) {
	log.Printf("Starting data sync from %s", csvPath)
	file, err := os.Open(csvPath)
	if err != nil {
		log.Printf("Error opening CSV at %s: %v", csvPath, err)
		return
	}
	defer file.Close()

	// Robust BOM handling
	content := make([]byte, 3)
	n, _ := file.Read(content)
	if n < 3 || content[0] != 0xEF || content[1] != 0xBB || content[2] != 0xBF {
		file.Seek(0, 0)
	}

	reader := csv.NewReader(file)
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		log.Println("Error reading CSV:", err)
		return
	}

	today := time.Now().Truncate(24 * time.Hour)
	importCount := 0

	for _, row := range records {
		// Clean the row
		for j := range row {
			row[j] = strings.TrimSpace(row[j])
		}

		// Skip header or empty rows
		if len(row) < 2 || row[0] == "" || strings.Contains(row[0], "ID") || strings.Contains(row[0], "短剧ID") {
			continue
		}

		dramaID := row[0]
		dramaName := row[1]

		// Update or create drama metadata
		var drama Drama
		if err := db.Where(Drama{ID: dramaID}).FirstOrCreate(&drama).Error; err != nil {
			log.Printf("Error creating drama %s: %v", dramaID, err)
			continue
		}
		drama.Name = dramaName
		db.Save(&drama)

		// Parse metrics safely
		plays, _ := strconv.Atoi(strings.ReplaceAll(row[2], ",", ""))
		uv, _ := strconv.Atoi(strings.ReplaceAll(row[3], ",", ""))
		followers, _ := strconv.Atoi(strings.ReplaceAll(row[4], ",", ""))
		avgWatchTime, _ := strconv.ParseFloat(row[5], 64)

		stat := DramaStat{
			DramaID:        dramaID,
			StatDate:       today,
			Plays:          plays,
			UV:             uv,
			Followers:      followers,
			AvgWatchTime:   avgWatchTime,
			CompletionRate: parsePercent(row[6]),
			BounceRate:     parsePercent(row[7]),
			D1Retention:    parsePercent(row[8]),
			D7Retention:    parsePercent(row[9]),
			ConvRate:       parsePercent(row[10]),
		}
		
		// UPSERT: Update if exists for today, else create
		if err := db.Where(DramaStat{DramaID: dramaID, StatDate: today}).Assign(stat).FirstOrCreate(&DramaStat{}).Error; err != nil {
			log.Printf("Error saving stat for %s: %v", dramaID, err)
		} else {
			importCount++
		}
	}
	log.Printf("Data sync completed. Imported/Updated %d records.", importCount)
}

// --- Handlers ---

func getSummary(c *gin.Context) {
	dramaID := c.Query("drama_id")
	cacheKey := RedisKeySummary
	if dramaID != "" {
		cacheKey = fmt.Sprintf("dashboard:summary:%s", dramaID)
	}

	// For summary, we might want to skip cache if we just synced
	if c.Query("refresh") != "true" {
		if val, err := rdb.Get(ctx, cacheKey).Result(); err == nil {
			var cachedData interface{}
			json.Unmarshal([]byte(val), &cachedData)
			JSONRes(c, 200, "success (cached)", cachedData)
			return
		}
	}

	var summary struct {
		TotalPlays     int64   `json:"total_plays"`
		TotalUV        int64   `json:"total_uv"`
		TotalFollowers int64   `json:"total_followers"`
		AvgCompletion  float64 `json:"avg_completion"`
		AvgD1          float64 `json:"avg_d1"`
	}

	// Use subquery to get only the latest stats for each drama to avoid double counting across days
	latestStats := db.Table("drama_stats").
		Select("drama_id, MAX(stat_date) as max_date").
		Group("drama_id")

	query := db.Table("drama_stats").
		Joins("JOIN (?) as ls ON drama_stats.drama_id = ls.drama_id AND drama_stats.stat_date = ls.max_date", latestStats)

	if dramaID != "" {
		query = query.Where("drama_stats.drama_id = ?", dramaID)
	}

	query.Select("SUM(plays) as total_plays, SUM(uv) as total_uv, SUM(followers) as total_followers, AVG(completion_rate) as avg_completion, AVG(d1_retention) as avg_d1").
		Scan(&summary)

	cacheVal, _ := json.Marshal(summary)
	rdb.Set(ctx, cacheKey, cacheVal, 60*time.Second)
	JSONRes(c, 200, "success", summary)
}

func getTrend(c *gin.Context) {
	dramaID := c.Query("drama_id")
	var results []struct {
		StatDate       time.Time `json:"stat_date"`
		TotalPlays     int64     `json:"plays"`
		TotalUV        int64     `json:"uv"`
		AvgCompletion  float64   `json:"completion_rate"`
	}

	query := db.Model(&DramaStat{})
	if dramaID != "" {
		query = query.Where("drama_id = ?", dramaID)
	}

	query.Select("stat_date, SUM(plays) as total_plays, SUM(uv) as total_uv, AVG(completion_rate) as avg_completion").
		Group("stat_date").
		Order("stat_date asc").
		Scan(&results)

	JSONRes(c, 200, "success", results)
}

func getDramaList(c *gin.Context) {
	var list []struct {
		ID             string  `json:"id"`
		DramaID        string  `json:"drama_id"`
		Name           string  `json:"name"`
		Plays          int     `json:"plays"`
		UV             int     `json:"uv"`
		CompletionRate float64 `json:"completion_rate"`
		D1Retention    float64 `json:"d1_retention"`
		ConvRate       float64 `json:"conv_rate"`
		BounceRate     float64 `json:"bounce_rate"`
		AvgWatchTime   float64 `json:"avg_watch_time"`
	}

	// More robust query to get latest stats per drama
	db.Table("dramas").
		Select("dramas.id, dramas.id as drama_id, dramas.name, ds.plays, ds.uv, ds.completion_rate, ds.d1_retention, ds.conv_rate, ds.bounce_rate, ds.avg_watch_time").
		Joins("JOIN drama_stats ds ON dramas.id = ds.drama_id").
		Joins("JOIN (SELECT drama_id, MAX(stat_date) as max_date FROM drama_stats GROUP BY drama_id) as latest ON ds.drama_id = latest.drama_id AND ds.stat_date = latest.max_date").
		Order("ds.plays DESC").
		Scan(&list)

	JSONRes(c, 200, "success", list)
}

func getDramaDetail(c *gin.Context) {
	id := c.Param("id")
	var stats []DramaStat
	db.Where("drama_id = ?", id).Order("stat_date asc").Find(&stats)
	if len(stats) == 0 {
		JSONRes(c, 404, "drama not found", nil)
		return
	}
	JSONRes(c, 200, "success", stats)
}

func main() {
	cfg := loadConfig()

	initDB(cfg.DSN)
	initRedis(cfg.RedisAddr, cfg.RedisPass)
	syncDataFromCSV(cfg.CSVPath)

	gin.SetMode(os.Getenv("GIN_MODE"))
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.DebugMode)
	}

	r := gin.Default()
	r.Use(cors.Default())

	api := r.Group("/api")
	{
		api.GET("/summary", getSummary)
		api.GET("/trend", getTrend)
		api.GET("/dramas", getDramaList)
		api.GET("/drama/:id", getDramaDetail)
		api.POST("/sync", func(c *gin.Context) {
			cfg := loadConfig()
			syncDataFromCSV(cfg.CSVPath)
			JSONRes(c, 200, "Sync triggered successfully", nil)
		})
		api.POST("/deduplicate", func(c *gin.Context) {
			// 物理去重逻辑：保留每个 drama_id 在每个日期下的 ID 最大的那条记录
			err := db.Exec(`
				DELETE FROM drama_stats 
				WHERE id NOT IN (
					SELECT max_id FROM (
						SELECT MAX(id) as max_id 
						FROM drama_stats 
						GROUP BY drama_id, stat_date
					) as t
				)`).Error
			if err != nil {
				JSONRes(c, 500, "Deduplication failed: "+err.Error(), nil)
				return
			}
			// 同时清理 Redis 缓存
			rdb.FlushDB(ctx)
			JSONRes(c, 200, "Database deduplicated successfully", nil)
		})
		api.POST("/upload", func(c *gin.Context) {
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
			
			syncDataFromCSV(dst)
			os.Remove(dst)
			JSONRes(c, 200, "File uploaded and synced successfully", nil)
		})
	}

	port := getEnv("PORT", "8080")
	fmt.Printf("Short-V Analytics Server starting on port %s\n", port)
	r.Run(":" + port)
}
