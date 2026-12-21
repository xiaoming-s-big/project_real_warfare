package models

import "time"

// External data stays separate from internal daily operating statistics.
type ExternalBatch struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Source       string    `gorm:"type:varchar(64);not null;uniqueIndex:idx_external_batch" json:"source"`
	Cutoff       time.Time `gorm:"precision:6;not null;uniqueIndex:idx_external_batch" json:"cutoff"`
	DramaCount   int       `json:"drama_count"`
	CommentCount int       `json:"comment_count"`
	CreatedAt    time.Time `json:"created_at"`
}

type ExternalDrama struct {
	BatchID         uint       `gorm:"primaryKey;autoIncrement:false" json:"batch_id"`
	VideoID         string     `gorm:"type:varchar(64);primaryKey" json:"video_id"`
	Name            string     `gorm:"type:varchar(255)" json:"name"`
	Tags            string     `gorm:"type:text" json:"tags"`
	Rating          *float64   `json:"rating"`
	TotalPlays      int64      `json:"total_plays"`
	TotalComments   int64      `json:"total_comments"`
	ReleasedAt      *time.Time `json:"released_at"`
	Episodes        int64      `json:"episodes"`
	LatestCommentAt *time.Time `json:"latest_comment_at"`
	Comments24h     int64      `json:"comments_24h"`
	Comments3d      int64      `json:"comments_3d"`
	Comments7d      int64      `json:"comments_7d"`
	Heat            int64      `json:"heat"`
}

type ExternalComment struct {
	BatchID     uint      `gorm:"primaryKey;autoIncrement:false;index:idx_external_comment_time,priority:1;index:idx_external_comment_video,priority:1" json:"batch_id"`
	CommentID   string    `gorm:"type:varchar(64);primaryKey" json:"comment_id"`
	VideoID     string    `gorm:"type:varchar(64);index:idx_external_comment_video,priority:2" json:"video_id"`
	DramaName   string    `gorm:"type:varchar(255)" json:"drama_name"`
	Author      string    `gorm:"type:varchar(255)" json:"author"`
	Content     string    `gorm:"type:longtext" json:"content"`
	CommentedAt time.Time `gorm:"index:idx_external_comment_time,priority:2;index:idx_external_comment_video,priority:3" json:"commented_at"`
	Region      string    `gorm:"type:varchar(255)" json:"region"`
	Likes       int64     `json:"likes"`
	Replies     int64     `json:"replies"`
	UserID      string    `gorm:"type:varchar(64)" json:"user_id"`
}
