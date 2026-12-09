package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	DSN       string
	RedisAddr string
	RedisPass string
	CSVPath   string
	ExtDB     struct {
		Enabled bool
		DSN     string
	}
	Kafka struct {
		Enabled bool
		Brokers []string
		Topic   string
		GroupID string
	}
}

func LoadConfig() Config {
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "3308")
	dbUser := getEnv("DB_USER", "root")
	dbPass := getEnv("DB_PASSWORD", "admin_root_123")
	dbName := getEnv("DB_NAME", "short_drama")

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		dbUser, dbPass, dbHost, dbPort, dbName)

	redisHost := getEnv("REDIS_HOST", "localhost")
	redisPort := getEnv("REDIS_PORT", "6379")
	redisPass := getEnv("REDIS_PASSWORD", "redis_pass_456")

	extEnabled := getEnv("EXT_DB_ENABLED", "false") == "true"
	extHost := getEnv("EXT_DB_HOST", "")
	extPort := getEnv("EXT_DB_PORT", "3306")
	extUser := getEnv("EXT_DB_USER", "")
	extPass := getEnv("EXT_DB_PASS", "")
	extName := getEnv("EXT_DB_NAME", "")
	extTLS := getEnv("EXT_DB_TLS", "false")

	extDSN := ""
	if extHost != "" {
		tlsParam := "false"
		if extTLS == "true" {
			tlsParam = "true"
		}
		extDSN = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local&tls=%s",
			extUser, extPass, extHost, extPort, extName, tlsParam)
	}

	kafkaEnabled := getEnv("KAFKA_ENABLED", "false") == "true"
	kafkaBrokers := strings.Split(getEnv("KAFKA_BROKERS", "localhost:9092"), ",")
	kafkaTopic := getEnv("KAFKA_TOPIC", "short_drama_stats")
	kafkaGroupID := getEnv("KAFKA_GROUP_ID", "dashboard_consumer")

	return Config{
		DSN:       dsn,
		RedisAddr: fmt.Sprintf("%s:%s", redisHost, redisPort),
		RedisPass: redisPass,
		CSVPath:   getEnv("CSV_PATH", "/app/data/drama-stats.csv"),
		ExtDB: struct {
			Enabled bool
			DSN     string
		}{
			Enabled: extEnabled,
			DSN:     extDSN,
		},
		Kafka: struct {
			Enabled bool
			Brokers []string
			Topic   string
			GroupID string
		}{
			Enabled: kafkaEnabled,
			Brokers: kafkaBrokers,
			Topic:   kafkaTopic,
			GroupID: kafkaGroupID,
		},
	}
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
