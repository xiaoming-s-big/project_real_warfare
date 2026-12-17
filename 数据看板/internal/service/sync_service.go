package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"github.com/segmentio/kafka-go"
	"gorm.io/gorm"
)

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
