package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/segmentio/kafka-go"
)

// MockMessage 匹配 Kafka 推送协议
type MockMessage struct {
	Platform             string  `json:"platform"`
	DramaID              int     `json:"drama_id"`
	DramaName            string  `json:"drama_name"`
	PlayCount            int     `json:"play_count"`
	UV                   int     `json:"uv"`
	FollowCount          int     `json:"follow_count"`
	AvgWatchSecond       float64 `json:"avg_watch_second"`
	CompleteRate         string  `json:"complete_rate"`
	JumpRate             string  `json:"jump_rate"`
	D1RetentionRate      string  `json:"d1_retention_rate"`
	D7RetentionRate      string  `json:"d7_retention_rate"`
	RecommendConvertRate string  `json:"recommend_convert_rate"`
	BuyCount             int     `json:"buy_count"`
	D1CommentCount       int     `json:"d1_comment_count"`
	D7CommentCount       int     `json:"d7_comment_count"`
	StatDate             string  `json:"stat_date"`
}

func main() {
	brokers := []string{"localhost:9092"}
	topic := "short_drama_stats"

	w := &kafka.Writer{
		Addr:     kafka.TCP(brokers...),
		Topic:    topic,
		Balancer: &kafka.LeastBytes{},
	}

	msg := MockMessage{
		Platform:             "2048_GO_MOCK",
		DramaID:              36,
		DramaName:            "Go测试短剧 - 妈妈陪儿子高考",
		PlayCount:            50000,
		UV:                   12000,
		FollowCount:          800,
		AvgWatchSecond:       95.5,
		CompleteRate:         "45.20%",
		JumpRate:             "30.00%",
		D1RetentionRate:      "12.50%",
		D7RetentionRate:      "2.00%",
		RecommendConvertRate: "8.10%",
		BuyCount:             150,
		D1CommentCount:       12,
		D7CommentCount:       45,
		StatDate:             time.Now().Format("2006-01-02"),
	}

	val, _ := json.Marshal(msg)
	
	err := w.WriteMessages(context.Background(),
		kafka.Message{
			Value: val,
		},
	)
	if err != nil {
		log.Fatal("failed to write messages:", err)
	}

	if err := w.Close(); err != nil {
		log.Fatal("failed to close writer:", err)
	}

	fmt.Printf("🚀 [Go Mock] 数据已推送到 Kafka: %s\n", topic)
	fmt.Printf("内容: %s\n", string(val))
}
