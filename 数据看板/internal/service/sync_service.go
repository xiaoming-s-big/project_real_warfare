package service

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/integration/huangya"
	"drama-dashboard/internal/models"
	"github.com/segmentio/kafka-go"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func SyncDataFromHuangya(baseURL string, statDate string) error {
	client := huangya.NewClient(baseURL)
	items, err := client.FetchDramaStats(statDate)
	if err != nil {
		return err
	}
	return huangya.SyncData(database.DB, items)
}

func ParsePercent(v interface{}) float64 {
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

func ParseDate(s string) (time.Time, error) {
	layouts := []string{"2006-01-02", "2006/01/02", "20060102", "01/02/06"}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.Truncate(24 * time.Hour), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date format: %s", s)
}

func SyncDataFromCSV(csvPath string) {
	log.Printf("Starting data sync from %s", csvPath)
	file, err := os.Open(csvPath)
	if err != nil {
		log.Printf("Error opening CSV at %s: %v", csvPath, err)
		return
	}
	defer file.Close()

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

	if len(records) < 2 {
		log.Println("CSV is empty or only contains header")
		return
	}

	headerIdx := -1
	for i, row := range records {
		for _, col := range row {
			if strings.Contains(col, "短剧ID") || strings.Contains(col, "ID") {
				headerIdx = i
				break
			}
		}
		if headerIdx != -1 {
			break
		}
	}

	if headerIdx == -1 {
		log.Println("Could not find header row in CSV")
		return
	}

	header := records[headerIdx]
	colMap := make(map[string]int)
	for i, col := range header {
		colMap[strings.TrimSpace(col)] = i
	}

	getIdx := func(names ...string) int {
		for _, name := range names {
			if idx, ok := colMap[name]; ok {
				return idx
			}
			for colName, idx := range colMap {
				if strings.Contains(colName, name) {
					return idx
				}
			}
		}
		return -1
	}

	idxID := getIdx("短剧ID", "ID")
	idxName := getIdx("短剧名称", "名称", "Name")
	idxPlays := getIdx("播放次数", "播放量", "Plays", "play_count")
	idxUV := getIdx("独立用户", "UV", "uv")
	idxFollowers := getIdx("追剧人数", "关注", "Followers", "follow_count")
	idxAvgTime := getIdx("平均观看", "播放时长", "AvgWatchTime", "avg_watch_second")
	idxCompletion := getIdx("完播率", "Completion", "complete_rate")
	idxBounce := getIdx("跳出率", "Bounce", "jump_rate")
	idxD1 := getIdx("D1留存", "次留", "Retention", "d1_retention_rate")
	idxD7 := getIdx("D7留存", "七留", "d7_retention_rate")
	idxConv := getIdx("推荐转化", "转化率", "ConvRate", "recommend_convert_rate")
	idxBuy := getIdx("购买次数", "BuyCount", "buy_count")
	idxD1Comment := getIdx("D1评论", "d1_comment")
	idxD7Comment := getIdx("D7评论", "d7_comment")
	idxPlatform := getIdx("平台", "Platform", "platform")
	idxDate := getIdx("日期", "StatDate", "Date", "时间", "stat_date")

	today := time.Now().Truncate(24 * time.Hour)
	
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		var stats []models.DramaStat
		for i, row := range records {
			if i <= headerIdx {
				continue
			}
			for j := range row {
				row[j] = strings.TrimSpace(row[j])
			}
			if len(row) < 2 || (idxID != -1 && row[idxID] == "") || (idxID != -1 && strings.Contains(row[idxID], "ID")) {
				continue
			}

			val := func(idx int) string {
				if idx != -1 && idx < len(row) {
					return row[idx]
				}
				return ""
			}

			dramaID := val(idxID)
			dramaName := val(idxName)

			rowDate := today
			if dateStr := val(idxDate); dateStr != "" {
				if parsedDate, err := ParseDate(dateStr); err == nil {
					rowDate = parsedDate
				}
			}

			plays, _ := strconv.Atoi(strings.ReplaceAll(val(idxPlays), ",", ""))
			uv, _ := strconv.Atoi(strings.ReplaceAll(val(idxUV), ",", ""))
			followers, _ := strconv.Atoi(strings.ReplaceAll(val(idxFollowers), ",", ""))
			avgWatchTime, _ := strconv.ParseFloat(val(idxAvgTime), 64)
			buyCount, _ := strconv.Atoi(strings.ReplaceAll(val(idxBuy), ",", ""))
			d1Comment, _ := strconv.Atoi(strings.ReplaceAll(val(idxD1Comment), ",", ""))
			d7Comment, _ := strconv.Atoi(strings.ReplaceAll(val(idxD7Comment), ",", ""))

			stats = append(stats, models.DramaStat{
				Platform:             val(idxPlatform),
				DramaID:              dramaID,
				DramaName:            dramaName,
				StatDate:             rowDate,
				PlayCount:            plays,
				UV:                   uv,
				FollowCount:          followers,
				AvgWatchSecond:       avgWatchTime,
				CompleteRate:         ParsePercent(val(idxCompletion)),
				JumpRate:             ParsePercent(val(idxBounce)),
				D1RetentionRate:      ParsePercent(val(idxD1)),
				D7RetentionRate:      ParsePercent(val(idxD7)),
				RecommendConvertRate: ParsePercent(val(idxConv)),
				BuyCount:             buyCount,
				D1CommentCount:       d1Comment,
				D7CommentCount:       d7Comment,
			})
		}
		return database.SaveDramaStats(tx, stats)
	})

	if err != nil {
		log.Printf("Data sync failed: %v", err)
	} else {
		log.Printf("Data sync completed successfully.")
		database.RDB.FlushDB(context.Background())
	}
}

func SyncDataFromExternal(extDSN string) error {
	log.Println("Starting data sync from external database...")
	
	extDB, err := gorm.Open(mysql.Open(extDSN), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("failed to connect to external DB: %v", err)
	}

	type RawStat struct {
		Platform             string    `gorm:"column:platform"`
		DramaID              string    `gorm:"column:drama_id"`
		DramaName            string    `gorm:"column:drama_name"`
		StatDate             time.Time `gorm:"column:stat_date"`
		PlayCount            int       `gorm:"column:play_count"`
		UV                   int       `gorm:"column:uv"`
		FollowCount          int       `gorm:"column:follow_count"`
		AvgWatchSecond       float64   `gorm:"column:avg_watch_second"`
		CompleteRate         float64   `gorm:"column:complete_rate"`
		JumpRate             float64   `gorm:"column:jump_rate"`
		D1RetentionRate      float64   `gorm:"column:d1_retention_rate"`
		D7RetentionRate      float64   `gorm:"column:d7_retention_rate"`
		RecommendConvertRate float64   `gorm:"column:recommend_convert_rate"`
		BuyCount             int       `gorm:"column:buy_count"`
		D1CommentCount       int       `gorm:"column:d1_comment_count"`
		D7CommentCount       int       `gorm:"column:d7_comment_count"`
	}

	var rawStats []RawStat
	if err := extDB.Table("drama_stats").Find(&rawStats).Error; err != nil {
		return fmt.Errorf("failed to fetch data from external DB: %v", err)
	}

	if len(rawStats) == 0 {
		log.Println("No data found in external database")
		return nil
	}

	return database.DB.Transaction(func(tx *gorm.DB) error {
		var stats []models.DramaStat
		for _, rs := range rawStats {
			stats = append(stats, models.DramaStat{
				Platform:             rs.Platform,
				DramaID:              rs.DramaID,
				DramaName:            rs.DramaName,
				StatDate:             rs.StatDate,
				PlayCount:            rs.PlayCount,
				UV:                   rs.UV,
				FollowCount:          rs.FollowCount,
				AvgWatchSecond:       rs.AvgWatchSecond,
				CompleteRate:         rs.CompleteRate,
				JumpRate:             rs.JumpRate,
				D1RetentionRate:      rs.D1RetentionRate,
				D7RetentionRate:      rs.D7RetentionRate,
				RecommendConvertRate: rs.RecommendConvertRate,
				BuyCount:             rs.BuyCount,
				D1CommentCount:       rs.D1CommentCount,
				D7CommentCount:       rs.D7CommentCount,
			})
		}
		return database.SaveDramaStats(tx, stats)
	})
}

type KafkaPushMessage struct {
	Platform             string      `json:"platform"`
	DramaID              interface{} `json:"drama_id"`
	DramaName            string      `json:"drama_name"`
	PlayCount            int         `json:"play_count"`
	UV                   int         `json:"uv"`
	FollowCount          int         `json:"follow_count"`
	AvgWatchSecond       float64     `json:"avg_watch_second"`
	CompleteRate         interface{} `json:"complete_rate"`
	JumpRate             interface{} `json:"jump_rate"`
	D1RetentionRate      interface{} `json:"d1_retention_rate"`
	D7RetentionRate      interface{} `json:"d7_retention_rate"`
	RecommendConvertRate interface{} `json:"recommend_convert_rate"`
	BuyCount             interface{} `json:"buy_count"`
	D1CommentCount       int         `json:"d1_comment_count"`
	D7CommentCount       int         `json:"d7_comment_count"`
	StatDate             string      `json:"stat_date"`
}

func StartKafkaConsumer(brokers []string, topic, groupID string) {
	log.Printf("Starting Kafka consumer: brokers=%v, topic=%s, group=%s", brokers, topic, groupID)
	
	r := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  brokers,
		GroupID:  groupID,
		Topic:    topic,
		MinBytes: 10e3,
		MaxBytes: 10e6,
	})
	defer r.Close()

	for {
		m, err := r.ReadMessage(context.Background())
		if err != nil {
			log.Printf("Error reading kafka message: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		var msg KafkaPushMessage
		if err := json.Unmarshal(m.Value, &msg); err != nil {
			log.Printf("Error unmarshaling kafka message: %v", err)
			continue
		}

		if err := ProcessKafkaMessage(msg); err != nil {
			log.Printf("Error processing kafka message: %v", err)
		}
	}
}

func ProcessKafkaMessage(msg KafkaPushMessage) error {
	dramaID := fmt.Sprintf("%v", msg.DramaID)
	if dramaID == "" || dramaID == "<nil>" {
		return fmt.Errorf("invalid drama_id")
	}

	statDate, err := ParseDate(msg.StatDate)
	if err != nil {
		return fmt.Errorf("invalid stat_date: %v", err)
	}

	buyCount := 0
	switch v := msg.BuyCount.(type) {
	case float64:
		buyCount = int(v)
	case string:
		buyCount, _ = strconv.Atoi(v)
	}

	return database.DB.Transaction(func(tx *gorm.DB) error {
		stat := models.DramaStat{
			Platform:             msg.Platform,
			DramaID:              dramaID,
			DramaName:            msg.DramaName,
			StatDate:             statDate,
			PlayCount:            msg.PlayCount,
			UV:                   msg.UV,
			FollowCount:          msg.FollowCount,
			AvgWatchSecond:       msg.AvgWatchSecond,
			CompleteRate:         ParsePercent(msg.CompleteRate),
			JumpRate:             ParsePercent(msg.JumpRate),
			D1RetentionRate:      ParsePercent(msg.D1RetentionRate),
			D7RetentionRate:      ParsePercent(msg.D7RetentionRate),
			RecommendConvertRate: ParsePercent(msg.RecommendConvertRate),
			BuyCount:             buyCount,
			D1CommentCount:       msg.D1CommentCount,
			D7CommentCount:       msg.D7CommentCount,
		}

		if err := database.SaveDramaStats(tx, []models.DramaStat{stat}); err != nil {
			return err
		}
		
		database.RDB.FlushDB(context.Background())
		log.Printf("✅ Kafka data synced and cache flushed: %s - %s", dramaID, msg.StatDate)
		return nil
	})
}
