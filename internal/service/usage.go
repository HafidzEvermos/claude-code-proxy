package service

import (
	"context"
	"fmt"
	"time"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/HafidzEvermos/claude-code-proxy/internal/repository"
	"github.com/google/uuid"
)

// pricing per million tokens (as of 2025, adjust as needed)
var modelPricing = map[string][2]float64{
	"claude-opus-4-7":           {15.0, 75.0},
	"claude-sonnet-4-6":         {3.0, 15.0},
	"claude-haiku-4-5-20251001": {0.8, 4.0},
}

type UsageLogRepo interface {
	Create(ctx context.Context, log *domain.UsageLog) error
	Aggregate(ctx context.Context, f repository.UsageFilter) ([]domain.UsageLog, error)
	Summarize(ctx context.Context, f repository.UsageFilter) ([]repository.UsageSummary, error)
}

type UsageService struct {
	logs UsageLogRepo
}

func NewUsageService(logs UsageLogRepo) *UsageService {
	return &UsageService{logs: logs}
}

func (s *UsageService) Record(ctx context.Context, userID uuid.UUID, model, endpoint string, inputTokens, outputTokens int) error {
	cost := calcCost(model, inputTokens, outputTokens)

	entry := &domain.UsageLog{
		ID:           uuid.New(),
		UserID:       userID,
		Model:        model,
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		CostUSD:      cost,
		Endpoint:     endpoint,
		CreatedAt:    time.Now().UTC(),
	}

	if err := s.logs.Create(ctx, entry); err != nil {
		return fmt.Errorf("[service.UsageService.Record] create: %w", err)
	}
	return nil
}

func (s *UsageService) Query(ctx context.Context, f repository.UsageFilter) ([]domain.UsageLog, error) {
	logs, err := s.logs.Aggregate(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("[service.UsageService.Query] aggregate: %w", err)
	}
	return logs, nil
}

func (s *UsageService) Summary(ctx context.Context, f repository.UsageFilter) ([]repository.UsageSummary, error) {
	summary, err := s.logs.Summarize(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("[service.UsageService.Summary] summarize: %w", err)
	}
	return summary, nil
}

func calcCost(model string, input, output int) float64 {
	pricing, ok := modelPricing[model]
	if !ok {
		return 0
	}
	return float64(input)/1_000_000*pricing[0] + float64(output)/1_000_000*pricing[1]
}
