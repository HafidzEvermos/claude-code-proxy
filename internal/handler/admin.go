package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/HafidzEvermos/claude-code-proxy/internal/repository"
	"github.com/google/uuid"
)

type UserManager interface {
	CreateUser(ctx context.Context, name, email string, dailyLimit int) (*domain.User, string, error)
	RevokeUser(ctx context.Context, id uuid.UUID) error
	UpdateUser(ctx context.Context, id uuid.UUID, name string, dailyLimit int) (*domain.User, error)
	ListUsers(ctx context.Context) ([]domain.User, error)
}

type UsageQuerier interface {
	Query(ctx context.Context, f repository.UsageFilter) ([]domain.UsageLog, error)
	Summary(ctx context.Context, f repository.UsageFilter) ([]repository.UsageSummary, error)
}

type AdminHandler struct {
	users UserManager
	usage UsageQuerier
	token string
}

func NewAdminHandler(users UserManager, usage UsageQuerier, adminToken string) *AdminHandler {
	return &AdminHandler{users: users, usage: usage, token: adminToken}
}

func (h *AdminHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != h.token {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/admin")

	switch {
	case r.Method == http.MethodPost && path == "/users":
		h.createUser(w, r)
	case r.Method == http.MethodGet && path == "/users":
		h.listUsers(w, r)
	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/users/"):
		h.revokeUser(w, r, strings.TrimPrefix(path, "/users/"))
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/users/"):
		h.updateUser(w, r, strings.TrimPrefix(path, "/users/"))
	case r.Method == http.MethodGet && path == "/usage":
		h.getUsage(w, r)
	case r.Method == http.MethodGet && path == "/usage/summary":
		h.getUsageSummary(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func (h *AdminHandler) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string `json:"name"`
		Email           string `json:"email"`
		DailyTokenLimit int    `json:"daily_token_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}

	user, plain, err := h.users.CreateUser(r.Context(), req.Name, req.Email, req.DailyTokenLimit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"id":                user.ID,
		"name":              user.FullName,
		"email":             user.Email,
		"daily_token_limit": user.DailyTokenLimit,
		"token":             plain, // shown once
	})
}

func (h *AdminHandler) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.ListUsers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	type userView struct {
		ID              uuid.UUID `json:"id"`
		FullName        string    `json:"name"`
		Email           string    `json:"email"`
		DailyTokenLimit int       `json:"daily_token_limit"`
		IsActive        bool      `json:"is_active"`
		CreatedAt       time.Time `json:"created_at"`
	}
	views := make([]userView, len(users))
	for i, u := range users {
		views[i] = userView{
			ID: u.ID, FullName: u.FullName, Email: u.Email,
			DailyTokenLimit: u.DailyTokenLimit,
			IsActive:        u.IsActive, CreatedAt: u.CreatedAt,
		}
	}
	writeJSON(w, http.StatusOK, views)
}

func (h *AdminHandler) revokeUser(w http.ResponseWriter, r *http.Request, rawID string) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}

	if err := h.users.RevokeUser(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AdminHandler) updateUser(w http.ResponseWriter, r *http.Request, rawID string) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}

	var req struct {
		Name            string `json:"name"`
		DailyTokenLimit int    `json:"daily_token_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}

	user, err := h.users.UpdateUser(r.Context(), id, req.Name, req.DailyTokenLimit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *AdminHandler) getUsage(w http.ResponseWriter, r *http.Request) {
	f, err := parseUsageFilter(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	logs, err := h.usage.Query(r.Context(), f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (h *AdminHandler) getUsageSummary(w http.ResponseWriter, r *http.Request) {
	f, err := parseUsageFilter(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	summary, err := h.usage.Summary(r.Context(), f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	type summaryView struct {
		UserID       uuid.UUID `json:"user_id"`
		Name         string    `json:"name"`
		Email        string    `json:"email"`
		InputTokens  int       `json:"input_tokens"`
		OutputTokens int       `json:"output_tokens"`
		CostUSD      float64   `json:"cost_usd"`
		RequestCount int       `json:"request_count"`
	}
	views := make([]summaryView, len(summary))
	for i, s := range summary {
		views[i] = summaryView{
			UserID: s.UserID, Name: s.FullName, Email: s.Email,
			InputTokens: s.InputTokens, OutputTokens: s.OutputTokens,
			CostUSD: s.CostUSD, RequestCount: s.RequestCount,
		}
	}
	writeJSON(w, http.StatusOK, views)
}

func parseUsageFilter(r *http.Request) (repository.UsageFilter, error) {
	q := r.URL.Query()
	f := repository.UsageFilter{}

	if v := q.Get("user_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return f, fmt.Errorf("invalid user_id")
		}
		f.UserID = &id
	}
	if v := q.Get("start"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, fmt.Errorf("invalid start date")
		}
		f.StartDate = &t
	}
	if v := q.Get("end"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, fmt.Errorf("invalid end date")
		}
		f.EndDate = &t
	}
	return f, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
