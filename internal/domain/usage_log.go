package domain

import (
	"time"

	"github.com/google/uuid"
)

type UsageLog struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Model        string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	Endpoint     string
	CreatedAt    time.Time
}
