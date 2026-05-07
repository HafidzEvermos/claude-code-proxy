package handler

import (
	"context"
	_ "embed"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/HafidzEvermos/claude-code-proxy/internal/repository"
	"github.com/google/uuid"
)

type MeAuthServicer interface {
	Authenticate(ctx context.Context, plainToken string) (*domain.User, error)
}

type MeUsageReader interface {
	TodayTotalForUser(ctx context.Context, userID uuid.UUID) (int, error)
	DailyByUser(ctx context.Context, userID uuid.UUID, days int) ([]repository.DailyUsage, error)
}

type MeHandler struct {
	auth  MeAuthServicer
	usage MeUsageReader
	tmpl  *template.Template
}

//go:embed me.html
var meHTML string

func NewMeHandler(auth MeAuthServicer, usage MeUsageReader) (*MeHandler, error) {
	tmpl, err := template.New("me").Parse(meHTML)
	if err != nil {
		return nil, err
	}
	return &MeHandler{auth: auth, usage: usage, tmpl: tmpl}, nil
}

func (h *MeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/me":
		h.profile(w, r, user)
	case r.Method == http.MethodGet && r.URL.Path == "/me/usage":
		h.todayUsage(w, r, user)
	case r.Method == http.MethodGet && r.URL.Path == "/me/usage/history":
		h.history(w, r, user)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func (h *MeHandler) authenticate(w http.ResponseWriter, r *http.Request) (*domain.User, bool) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing authorization"})
		return nil, false
	}

	user, err := h.auth.Authenticate(r.Context(), token)
	if err != nil {
		slog.Error("me auth error", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return nil, false
	}
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return nil, false
	}
	return user, true
}

func (h *MeHandler) profile(w http.ResponseWriter, r *http.Request, user *domain.User) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.renderHTML(w, r, user)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                user.ID,
		"name":              user.FullName,
		"email":             user.Email,
		"daily_token_limit": user.DailyTokenLimit,
	})
}

func (h *MeHandler) todayUsage(w http.ResponseWriter, r *http.Request, user *domain.User) {
	used, err := h.usage.TodayTotalForUser(r.Context(), user.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	resp := map[string]any{
		"date":        time.Now().UTC().Format("2006-01-02"),
		"tokens_used": used,
		"daily_limit": user.DailyTokenLimit,
		"unlimited":   user.DailyTokenLimit == 0,
	}
	if user.DailyTokenLimit > 0 {
		resp["percent_used"] = float64(used) / float64(user.DailyTokenLimit) * 100
		resp["tokens_remaining"] = user.DailyTokenLimit - used
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *MeHandler) history(w http.ResponseWriter, r *http.Request, user *domain.User) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 90 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "days must be 1-90"})
			return
		}
		days = n
	}

	daily, err := h.usage.DailyByUser(r.Context(), user.ID, days)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	type dayView struct {
		Date         string  `json:"date"`
		InputTokens  int     `json:"input_tokens"`
		OutputTokens int     `json:"output_tokens"`
		CostUSD      float64 `json:"cost_usd"`
		RequestCount int     `json:"request_count"`
	}
	views := make([]dayView, len(daily))
	for i, d := range daily {
		views[i] = dayView{
			Date:         d.Date.Format("2006-01-02"),
			InputTokens:  d.InputTokens,
			OutputTokens: d.OutputTokens,
			CostUSD:      d.CostUSD,
			RequestCount: d.RequestCount,
		}
	}
	writeJSON(w, http.StatusOK, views)
}

type htmlData struct {
	Name            string
	Email           string
	DailyTokenLimit int
	TokensUsed      int
	PercentUsed     float64
	Unlimited       bool
}

func (h *MeHandler) renderHTML(w http.ResponseWriter, r *http.Request, user *domain.User) {
	used, err := h.usage.TodayTotalForUser(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	data := htmlData{
		Name:            user.FullName,
		Email:           user.Email,
		DailyTokenLimit: user.DailyTokenLimit,
		TokensUsed:      used,
		Unlimited:       user.DailyTokenLimit == 0,
	}
	if user.DailyTokenLimit > 0 {
		data.PercentUsed = float64(used) / float64(user.DailyTokenLimit) * 100
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.Execute(w, data); err != nil {
		slog.Error("me template", "err", err)
	}
}
