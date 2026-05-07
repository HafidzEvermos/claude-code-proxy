package service

import (
	"context"
	"fmt"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/HafidzEvermos/claude-code-proxy/internal/util"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type UserRepo interface {
	FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	FindAll(ctx context.Context) ([]domain.User, error)
	Create(ctx context.Context, u *domain.User) error
	Update(ctx context.Context, u *domain.User) error
	SumTokensToday(ctx context.Context, userID uuid.UUID) (int, error)
}

type AuthService struct {
	users UserRepo
	// tokenIndex maps token hash prefix → user ID for fast lookup.
	// For MVP: scan all active users and compare bcrypt. Acceptable at low user counts.
}

func NewAuthService(users UserRepo) *AuthService {
	return &AuthService{users: users}
}

// Authenticate validates a plain Bearer token against stored hashes.
// Returns the matching user or nil if not found / inactive.
func (s *AuthService) Authenticate(ctx context.Context, plainToken string) (*domain.User, error) {
	all, err := s.users.FindAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("[service.AuthService.Authenticate] list users: %w", err)
	}

	for i := range all {
		u := &all[i]
		if !u.IsActive {
			continue
		}
		if err := bcrypt.CompareHashAndPassword([]byte(u.TokenHash), []byte(plainToken)); err == nil {
			return u, nil
		}
	}
	return nil, nil
}

// CheckRateLimit returns an error if the user has exceeded their daily token budget.
func (s *AuthService) CheckRateLimit(ctx context.Context, u *domain.User) error {
	if u.DailyTokenLimit == 0 {
		return nil
	}

	used, err := s.users.SumTokensToday(ctx, u.ID)
	if err != nil {
		return fmt.Errorf("[service.AuthService.CheckRateLimit] sum tokens: %w", err)
	}

	if used >= u.DailyTokenLimit {
		return fmt.Errorf("daily token limit of %d exceeded (used %d)", u.DailyTokenLimit, used)
	}
	return nil
}

// CreateUser generates a new user with a random token, stores the hash, returns the plain token.
func (s *AuthService) CreateUser(ctx context.Context, name, email string, dailyLimit int) (user *domain.User, plainToken string, err error) {
	plain, err := generateToken()
	if err != nil {
		return nil, "", fmt.Errorf("[service.AuthService.CreateUser] generate token: %w", err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return nil, "", fmt.Errorf("[service.AuthService.CreateUser] hash token: %w", err)
	}

	u := &domain.User{
		ID:              uuid.New(),
		FullName:        name,
		Email:           email,
		TokenHash:       string(hash),
		DailyTokenLimit: dailyLimit,
		IsActive:        true,
	}

	if err := s.users.Create(ctx, u); err != nil {
		return nil, "", fmt.Errorf("[service.AuthService.CreateUser] create: %w", err)
	}

	return u, plain, nil
}

// RevokeUser sets is_active=false for a user.
func (s *AuthService) RevokeUser(ctx context.Context, id uuid.UUID) error {
	u, err := s.users.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("[service.AuthService.RevokeUser] find: %w", err)
	}
	if u == nil {
		return fmt.Errorf("user not found")
	}

	u.IsActive = false
	if err := s.users.Update(ctx, u); err != nil {
		return fmt.Errorf("[service.AuthService.RevokeUser] update: %w", err)
	}
	return nil
}

// UpdateUser updates name and/or daily limit.
func (s *AuthService) UpdateUser(ctx context.Context, id uuid.UUID, name string, dailyLimit int) (*domain.User, error) {
	u, err := s.users.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("[service.AuthService.UpdateUser] find: %w", err)
	}
	if u == nil {
		return nil, fmt.Errorf("user not found")
	}

	if name != "" {
		u.FullName = name
	}
	if dailyLimit >= 0 {
		u.DailyTokenLimit = dailyLimit
	}

	if err := s.users.Update(ctx, u); err != nil {
		return nil, fmt.Errorf("[service.AuthService.UpdateUser] update: %w", err)
	}
	return u, nil
}

// ListUsers returns all users.
func (s *AuthService) ListUsers(ctx context.Context) ([]domain.User, error) {
	users, err := s.users.FindAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("[service.AuthService.ListUsers] list: %w", err)
	}
	return users, nil
}

// generateToken creates a cryptographically random hex token.
func generateToken() (string, error) {
	b, err := util.RandomBytes(32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", b), nil
}
