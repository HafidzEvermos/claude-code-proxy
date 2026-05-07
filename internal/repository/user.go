package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/google/uuid"
)

type UserRepository struct {
	db     *sql.DB
	schema string
}

func NewUserRepository(db *sql.DB, schema string) *UserRepository {
	return &UserRepository{db: db, schema: schema}
}

func (r *UserRepository) tbl(name string) string {
	return fmt.Sprintf(`"%s".%s`, r.schema, name)
}

func (r *UserRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	q := fmt.Sprintf(`
		SELECT id, full_name, email, token_hash, daily_token_limit, is_active, created_at
		FROM %s WHERE id = $1`, r.tbl("users"))

	u := &domain.User{}
	err := r.db.QueryRowContext(ctx, q, id).Scan(
		&u.ID, &u.FullName, &u.Email, &u.TokenHash,
		&u.DailyTokenLimit, &u.IsActive, &u.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("[repository.UserRepository.FindByID] query: %w", err)
	}
	return u, nil
}

func (r *UserRepository) FindAll(ctx context.Context) ([]domain.User, error) {
	q := fmt.Sprintf(`
		SELECT id, full_name, email, token_hash, daily_token_limit, is_active, created_at
		FROM %s ORDER BY created_at DESC`, r.tbl("users"))

	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("[repository.UserRepository.FindAll] query: %w", err)
	}
	defer rows.Close()

	var users []domain.User
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(
			&u.ID, &u.FullName, &u.Email, &u.TokenHash,
			&u.DailyTokenLimit, &u.IsActive, &u.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("[repository.UserRepository.FindAll] scan: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("[repository.UserRepository.FindAll] rows: %w", err)
	}
	return users, nil
}

func (r *UserRepository) Create(ctx context.Context, u *domain.User) error {
	q := fmt.Sprintf(`
		INSERT INTO %s (id, full_name, email, token_hash, daily_token_limit, is_active, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, r.tbl("users"))

	_, err := r.db.ExecContext(ctx, q,
		u.ID, u.FullName, u.Email, u.TokenHash,
		u.DailyTokenLimit, u.IsActive, u.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("[repository.UserRepository.Create] exec: %w", err)
	}
	return nil
}

func (r *UserRepository) Update(ctx context.Context, u *domain.User) error {
	q := fmt.Sprintf(`
		UPDATE %s
		SET full_name = $1, daily_token_limit = $2, is_active = $3
		WHERE id = $4`, r.tbl("users"))

	_, err := r.db.ExecContext(ctx, q, u.FullName, u.DailyTokenLimit, u.IsActive, u.ID)
	if err != nil {
		return fmt.Errorf("[repository.UserRepository.Update] exec: %w", err)
	}
	return nil
}

func (r *UserRepository) SumTokensToday(ctx context.Context, userID uuid.UUID) (int, error) {
	q := fmt.Sprintf(`
		SELECT COALESCE(SUM(input_tokens + output_tokens), 0)
		FROM %s
		WHERE user_id = $1 AND created_at >= $2`, r.tbl("usage_logs"))

	midnight := time.Now().UTC().Truncate(24 * time.Hour)
	var total int
	err := r.db.QueryRowContext(ctx, q, userID, midnight).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("[repository.UserRepository.SumTokensToday] query: %w", err)
	}
	return total, nil
}
