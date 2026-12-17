package models

import "time"

type User struct {
	ID                 uint       `gorm:"primaryKey" json:"id"`
	Username           string     `gorm:"type:varchar(64);uniqueIndex;not null" json:"username"`
	PasswordHash       string     `gorm:"type:varchar(100);not null" json:"-"`
	Role               string     `gorm:"type:varchar(16);not null" json:"role"`
	Enabled            bool       `json:"enabled"`
	MustChangePassword bool       `json:"must_change_password"`
	Platforms          []string   `gorm:"serializer:json;type:json" json:"platforms"`
	Version            uint       `json:"-"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	DeletedAt          *time.Time `gorm:"index" json:"-"`
}

type LoginSession struct {
	TokenHash string `gorm:"type:char(64);primaryKey"`
	UserID    uint   `gorm:"index;not null"`
	Version   uint
	ExpiresAt time.Time `gorm:"index"`
}
