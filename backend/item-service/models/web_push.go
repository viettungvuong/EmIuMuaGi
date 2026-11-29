package models

import "time"

// A browser that gets the notification digest and nudges, like a phone's
// PushToken, through its push service (internal/webpush.go). Endpoint is where
// that service takes messages for it; P256dh and Auth are the keys they are
// encrypted with. A browser signed in as someone else before moves to whoever
// subscribed it last. Language and TimeZone as for a PushToken.
type WebPushSubscription struct {
	Endpoint  string    `gorm:"primaryKey;size:1024" json:"endpoint"`
	P256dh    string    `gorm:"size:255;not null" json:"-"`
	Auth      string    `gorm:"size:255;not null" json:"-"`
	Username  string    `gorm:"size:255;not null;index" json:"-"`
	Language  string    `gorm:"size:5;not null;default:vi" json:"language"`
	TimeZone  string    `gorm:"size:64;not null;default:''" json:"time_zone"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"-"`
}
