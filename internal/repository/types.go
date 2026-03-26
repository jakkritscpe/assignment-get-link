package repository

import "time"

type User struct {
	ID               int64
	Age              int
	Country          string
	SubscriptionType string
	CreatedAt        time.Time
}

type Content struct {
	ID              int64
	Title           string
	Genre           string
	PopularityScore float64
	CreatedAt       time.Time
}

type WatchHistory struct {
	ContentID int64
	Genre     string
	WatchedAt time.Time
}
