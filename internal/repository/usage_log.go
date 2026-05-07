package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/google/uuid"
)

type UsageLogRepository struct {
	db     *sql.DB
	schema string
}

func NewUsageLogRepository(db *sql.DB, schema string) *UsageLogRepository {
	return &UsageLogRepository{db: db, schema: schema}
}

func (r *UsageLogRepository) tbl(name string) string {
	return fmt.Sprintf(`"%s".%s`, r.schema, name)
}

func (r *UsageLogRepository) Create(ctx context.Context, log *domain.UsageLog) error {
	q := fmt.Sprintf(`
		INSERT INTO %s (id, user_id, model_name, input_tokens, output_tokens, cost_usd, endpoint, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, r.tbl("usage_logs"))

	_, err := r.db.ExecContext(ctx, q,
		log.ID, log.UserID, log.Model,
		log.InputTokens, log.OutputTokens, log.CostUSD,
		log.Endpoint, log.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("[repository.UsageLogRepository.Create] exec: %w", err)
	}
	return nil
}

type UsageFilter struct {
	UserID    *uuid.UUID
	StartDate *time.Time
	EndDate   *time.Time
}

func (r *UsageLogRepository) Aggregate(ctx context.Context, f UsageFilter) ([]domain.UsageLog, error) {
	q := fmt.Sprintf(`
		SELECT id, user_id, model_name, input_tokens, output_tokens, cost_usd, endpoint, created_at
		FROM %s WHERE 1=1`, r.tbl("usage_logs"))

	args := []any{}
	n := 1

	if f.UserID != nil {
		q += fmt.Sprintf(" AND user_id = $%d", n)
		args = append(args, *f.UserID)
		n++
	}
	if f.StartDate != nil {
		q += fmt.Sprintf(" AND created_at >= $%d", n)
		args = append(args, *f.StartDate)
		n++
	}
	if f.EndDate != nil {
		q += fmt.Sprintf(" AND created_at <= $%d", n)
		args = append(args, *f.EndDate)
		n++
	}

	q += " ORDER BY created_at DESC"

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("[repository.UsageLogRepository.Aggregate] query: %w", err)
	}
	defer rows.Close()

	var logs []domain.UsageLog
	for rows.Next() {
		var l domain.UsageLog
		if err := rows.Scan(
			&l.ID, &l.UserID, &l.Model,
			&l.InputTokens, &l.OutputTokens, &l.CostUSD,
			&l.Endpoint, &l.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("[repository.UsageLogRepository.Aggregate] scan: %w", err)
		}
		logs = append(logs, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("[repository.UsageLogRepository.Aggregate] rows: %w", err)
	}
	return logs, nil
}

type UsageSummary struct {
	UserID       uuid.UUID
	FullName     string
	Email        string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	RequestCount int
}

func (r *UsageLogRepository) Summarize(ctx context.Context, f UsageFilter) ([]UsageSummary, error) {
	q := fmt.Sprintf(`
		SELECT u.id, u.full_name, u.email,
		       COALESCE(SUM(l.input_tokens), 0)  AS input_tokens,
		       COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
		       COALESCE(SUM(l.cost_usd), 0)      AS cost_usd,
		       COUNT(l.id)                       AS request_count
		FROM %s u
		LEFT JOIN %s l ON l.user_id = u.id`, r.tbl("users"), r.tbl("usage_logs"))

	args := []any{}
	n := 1
	conds := []string{}

	if f.UserID != nil {
		conds = append(conds, fmt.Sprintf("u.id = $%d", n))
		args = append(args, *f.UserID)
		n++
	}
	if f.StartDate != nil {
		conds = append(conds, fmt.Sprintf("(l.created_at IS NULL OR l.created_at >= $%d)", n))
		args = append(args, *f.StartDate)
		n++
	}
	if f.EndDate != nil {
		conds = append(conds, fmt.Sprintf("(l.created_at IS NULL OR l.created_at <= $%d)", n))
		args = append(args, *f.EndDate)
		n++
	}
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " GROUP BY u.id, u.full_name, u.email ORDER BY cost_usd DESC"

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("[repository.UsageLogRepository.Summarize] query: %w", err)
	}
	defer rows.Close()

	var summaries []UsageSummary
	for rows.Next() {
		var s UsageSummary
		if err := rows.Scan(
			&s.UserID, &s.FullName, &s.Email,
			&s.InputTokens, &s.OutputTokens, &s.CostUSD, &s.RequestCount,
		); err != nil {
			return nil, fmt.Errorf("[repository.UsageLogRepository.Summarize] scan: %w", err)
		}
		summaries = append(summaries, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("[repository.UsageLogRepository.Summarize] rows: %w", err)
	}
	return summaries, nil
}

type DailyUsage struct {
	Date         time.Time
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	RequestCount int
}

func (r *UsageLogRepository) TodayTotalForUser(ctx context.Context, userID uuid.UUID) (int, error) {
	q := fmt.Sprintf(`
		SELECT COALESCE(SUM(input_tokens + output_tokens), 0)
		FROM %s
		WHERE user_id = $1 AND created_at >= $2`, r.tbl("usage_logs"))

	midnight := time.Now().UTC().Truncate(24 * time.Hour)
	var total int
	if err := r.db.QueryRowContext(ctx, q, userID, midnight).Scan(&total); err != nil {
		return 0, fmt.Errorf("[repository.UsageLogRepository.TodayTotalForUser] query: %w", err)
	}
	return total, nil
}

func (r *UsageLogRepository) DailyByUser(ctx context.Context, userID uuid.UUID, days int) ([]DailyUsage, error) {
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -(days - 1))

	q := fmt.Sprintf(`
		SELECT date_trunc('day', created_at) AS day,
		       COALESCE(SUM(input_tokens), 0)  AS input_tokens,
		       COALESCE(SUM(output_tokens), 0) AS output_tokens,
		       COALESCE(SUM(cost_usd), 0)      AS cost_usd,
		       COUNT(id)                       AS request_count
		FROM %s
		WHERE user_id = $1 AND created_at >= $2
		GROUP BY day
		ORDER BY day DESC`, r.tbl("usage_logs"))

	rows, err := r.db.QueryContext(ctx, q, userID, since)
	if err != nil {
		return nil, fmt.Errorf("[repository.UsageLogRepository.DailyByUser] query: %w", err)
	}
	defer rows.Close()

	var daily []DailyUsage
	for rows.Next() {
		var d DailyUsage
		if err := rows.Scan(&d.Date, &d.InputTokens, &d.OutputTokens, &d.CostUSD, &d.RequestCount); err != nil {
			return nil, fmt.Errorf("[repository.UsageLogRepository.DailyByUser] scan: %w", err)
		}
		daily = append(daily, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("[repository.UsageLogRepository.DailyByUser] rows: %w", err)
	}
	return daily, nil
}
