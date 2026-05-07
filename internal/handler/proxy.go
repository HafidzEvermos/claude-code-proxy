package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/HafidzEvermos/claude-code-proxy/internal/domain"
	"github.com/google/uuid"
)

type AuthServicer interface {
	Authenticate(ctx context.Context, plainToken string) (*domain.User, error)
	CheckRateLimit(ctx context.Context, u *domain.User) error
}

type UsageRecorder interface {
	Record(ctx context.Context, userID uuid.UUID, model, endpoint string, inputTokens, outputTokens int) error
}

type ProxyHandler struct {
	auth            AuthServicer
	usage           UsageRecorder
	anthropicAPIKey string
	anthropicBase   string
	httpClient      *http.Client
}

func NewProxyHandler(auth AuthServicer, usage UsageRecorder, anthropicAPIKey, anthropicBase string) *ProxyHandler {
	return &ProxyHandler{
		auth:            auth,
		usage:           usage,
		anthropicAPIKey: anthropicAPIKey,
		anthropicBase:   anthropicBase,
		httpClient:      &http.Client{Timeout: 10 * time.Minute},
	}
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		http.Error(w, `{"error":"missing authorization"}`, http.StatusUnauthorized)
		return
	}

	user, err := h.auth.Authenticate(r.Context(), token)
	if err != nil {
		slog.Error("auth error", "err", err, "path", r.URL.Path)
		http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	if err := h.auth.CheckRateLimit(r.Context(), user); err != nil {
		slog.Info("rate limit hit", "user_id", user.ID, "path", r.URL.Path)
		http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
		return
	}

	h.forward(w, r, user)
}

func (h *ProxyHandler) forward(w http.ResponseWriter, r *http.Request, user *domain.User) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"failed to read request"}`, http.StatusBadRequest)
		return
	}

	target := h.anthropicBase + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		slog.Error("build upstream request", "err", err)
		http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
		return
	}

	for k, vv := range r.Header {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Host") {
			continue
		}
		for _, v := range vv {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("Authorization", "Bearer "+h.anthropicAPIKey)
	if v := r.Header.Get("anthropic-version"); v != "" {
		req.Header.Set("anthropic-version", v)
	}

	upstreamStart := time.Now()
	resp, err := h.httpClient.Do(req)
	if err != nil {
		slog.Error("upstream request failed", "err", err, "user_id", user.ID, "path", r.URL.Path)
		http.Error(w, `{"error":"upstream error"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vv := range resp.Header {
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)

	isStream := strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream")
	if isStream {
		h.streamResponse(w, resp.Body, r.URL.Path, user)
	} else {
		h.bufferResponse(w, resp.Body, r.URL.Path, user)
	}

	slog.Info("upstream complete",
		"user_id", user.ID,
		"path", r.URL.Path,
		"status", resp.StatusCode,
		"upstream_ms", time.Since(upstreamStart).Milliseconds(),
		"streaming", isStream,
	)
}

func (h *ProxyHandler) streamResponse(w http.ResponseWriter, body io.Reader, path string, user *domain.User) {
	flusher, canFlush := w.(http.Flusher)

	var inputTokens, outputTokens int
	var model string

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024) // up to 1 MiB per SSE line

	for scanner.Scan() {
		line := scanner.Text()
		if _, err := w.Write([]byte(line + "\n")); err != nil {
			slog.Warn("client write failed", "err", err, "user_id", user.ID)
			return
		}
		if canFlush {
			flusher.Flush()
		}

		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			continue
		}

		var event sseEvent
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			continue
		}

		if event.Type == "message_start" && event.Message != nil {
			model = event.Message.Model
			if event.Message.Usage != nil {
				inputTokens = event.Message.Usage.InputTokens
			}
		}
		if event.Type == "message_delta" && event.Usage != nil {
			outputTokens = event.Usage.OutputTokens
		}
	}
	if err := scanner.Err(); err != nil {
		slog.Warn("sse scan error", "err", err, "user_id", user.ID)
	}

	h.recordUsage(user.ID, model, path, inputTokens, outputTokens)
}

func (h *ProxyHandler) bufferResponse(w http.ResponseWriter, body io.Reader, path string, user *domain.User) {
	data, err := io.ReadAll(body)
	if err != nil {
		slog.Error("read upstream response", "err", err, "user_id", user.ID)
		return
	}
	if _, err := w.Write(data); err != nil {
		slog.Warn("client write failed", "err", err, "user_id", user.ID)
	}

	var resp anthropicResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return
	}
	if resp.Usage == nil {
		return
	}

	h.recordUsage(user.ID, resp.Model, path, resp.Usage.InputTokens, resp.Usage.OutputTokens)
}

// recordUsage fires usage logging asynchronously. Failures are logged but never
// affect the served request.
func (h *ProxyHandler) recordUsage(userID uuid.UUID, model, path string, in, out int) {
	if model == "" || (in == 0 && out == 0) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.usage.Record(ctx, userID, model, path, in, out); err != nil {
			slog.Error("usage record failed", "err", err, "user_id", userID, "path", path)
		}
	}()
}

type sseEvent struct {
	Type    string      `json:"type"`
	Message *sseMessage `json:"message"`
	Usage   *tokenUsage `json:"usage"`
}

type sseMessage struct {
	Model string      `json:"model"`
	Usage *tokenUsage `json:"usage"`
}

type tokenUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type anthropicResponse struct {
	Model string      `json:"model"`
	Usage *tokenUsage `json:"usage"`
}
