package domain

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID              uuid.UUID
	FullName         string
	Email           string
	TokenHash       string
	DailyTokenLimit int
	IsActive        bool
	CreatedAt       time.Time
}
