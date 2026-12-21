package models

import (
	"time"
)

// SyncRecord records completed days, including successful empty responses.
type SyncRecord struct {
	Source    string    `gorm:"type:varchar(32);primaryKey;default:huangya"`
	StatDate  time.Time `gorm:"type:date;primaryKey"`
	Status    string    `gorm:"type:varchar(20);not null"`
	RowCount  int
	LastError string `gorm:"type:text"`
	UpdatedAt time.Time
}

type Drama struct {
	ID        string    `gorm:"primaryKey;type:varchar(50);autoIncrement:false;comment:短剧ID" json:"id"`
	Name      string    `gorm:"type:varchar(255);index;comment:短剧名称" json:"name"`
	CreatedAt time.Time `gorm:"comment:创建时间" json:"created_at"`
}

type DramaStat struct {
	ID                   uint      `gorm:"primaryKey;comment:自增ID" json:"id"`
	Platform             string    `gorm:"type:varchar(50);uniqueIndex:idx_drama_date;index;comment:平台名称(如119)" json:"platform"`
	DramaID              string    `gorm:"type:varchar(50);uniqueIndex:idx_drama_date;comment:短剧ID" json:"drama_id"`
	DramaName            string    `gorm:"type:varchar(255);comment:短剧名称(推送时标题)" json:"drama_name"`
	PlayCount            int       `gorm:"comment:播放次数" json:"play_count"`
	D1CommentCount       int       `gorm:"comment:当日新增评论数" json:"d1_comment_count"`
	D7CommentCount       int       `gorm:"comment:近7日累计评论数" json:"d7_comment_count"`
	FollowCount          int       `gorm:"comment:追剧人数" json:"follow_count"`
	AvgWatchSecond       float64   `gorm:"comment:平均观看秒数" json:"avg_watch_second"`
	CompleteRate         float64   `gorm:"comment:完播率(百分比)" json:"complete_rate"`
	JumpRate             float64   `gorm:"comment:跳出率(百分比)" json:"jump_rate"`
	D1RetentionRate      float64   `gorm:"comment:D1留存率(百分比)" json:"d1_retention_rate"`
	D7RetentionRate      float64   `gorm:"comment:D7留存率(百分比)" json:"d7_retention_rate"`
	RecommendConvertRate float64   `gorm:"comment:推荐转化率(百分比)" json:"recommend_convert_rate"`
	BuyCount             int       `gorm:"comment:购买次数" json:"buy_count"`
	UV                   int       `gorm:"comment:独立用户数" json:"uv"`
	StatDate             time.Time `gorm:"type:date;uniqueIndex:idx_drama_date;index:idx_stat_date;comment:统计日期" json:"stat_date"`
	CreatedAt            time.Time `gorm:"comment:首次拉取时间" json:"created_at"`
	UpdatedAt            time.Time `gorm:"comment:最后更新时间" json:"updated_at"`
}
