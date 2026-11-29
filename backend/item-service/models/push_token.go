package models

import "time"

// A phone that gets the notification digest (internal/notify.go). Token is its
// Expo push token; a phone signed in as someone else before moves to whoever
// registered it last. Language is "vi" or "en", what the digest is written in;
// TimeZone is where the phone's IP was when it last registered, what the times
// in it are written in ("" for Vietnam time).
type PushToken struct {
	Token     string    `gorm:"primaryKey;size:255" json:"token"`
	Username  string    `gorm:"size:255;not null;index" json:"-"`
	Language  string    `gorm:"size:5;not null;default:vi" json:"language"`
	TimeZone  string    `gorm:"size:64;not null;default:''" json:"time_zone"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"-"`
}
