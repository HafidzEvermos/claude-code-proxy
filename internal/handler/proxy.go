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

	"github.com/google/uuid"
	"github.com/hafidzilkhairi/ccproxy/internal/domain"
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
}

func NewProxyHandler(auth AuthServicer, usage UsageRecorder, anthropicAPIKey, anthropicBase string) *ProxyHandler {
	return &ProxyHandler{
		auth:            auth,
		usage:           usage,
		anthropicAPIKey: anthropicAPIKey,
		anthropicBase:   anthropicBase,
	}
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Extract employee token from Authorization header.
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

	// Copy headers, replace auth.
	for k, vv := range r.Header {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Host") {
			continue
		}
		for _, v := range vv {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("Authorization", "Bearer "+h.anthropicAPIKey)
	req.Header.Set("anthropic-version", r.Header.Get("anthropic-version"))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("upstream request failed", "err", err)
		http.Error(w, `{"error":"upstream error"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Copy response headers.
	for k, vv := range resp.Header {
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)

	contentType := resp.Header.Get("Content-Type")
	isStream := strings.Contains(contentType, "text/event-stream")

	if isStream {
		h.streamResponse(w, resp.Body, r.URL.Path, user, body)
	} else {
		h.bufferResponse(w, resp.Body, r.URL.Path, user, body)
	}
}

// streamResponse passes SSE chunks through to the client while collecting token counts.
func (h *ProxyHandler) streamResponse(w http.ResponseWriter, body io.Reader, path string, user *domain.User, reqBody []byte) {
	flusher, canFlush := w.(http.Flusher)

	var inputTokens, outputTokens int
	var model string

	scanner := bufio.NewScanner(body)
	for scanner.Scan() {
		line := scanner.Text()
		w.Write([]byte(line + "\n"))
		if canFlush {
			flusher.Flush()
		}

		// Parse SSE data lines for usage metadata.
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

	if model != "" && (inputTokens > 0 || outputTokens > 0) {
		go h.usage.Record(context.Background(), user.ID, model, path, inputTokens, outputTokens)
	}
}

// bufferResponse reads the full response, writes it, then logs usage.
func (h *ProxyHandler) bufferResponse(w http.ResponseWriter, body io.Reader, path string, user *domain.User, reqBody []byte) {
	data, err := io.ReadAll(body)
	if err != nil {
		slog.Error("read upstream response", "err", err)
		return
	}
	w.Write(data)

	var resp anthropicResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return
	}
	if resp.Model == "" || resp.Usage == nil {
		return
	}

	go h.usage.Record(context.Background(), user.ID, resp.Model, path, resp.Usage.InputTokens, resp.Usage.OutputTokens)
}

// SSE event shapes for token extraction.
type sseEvent struct {
	Type    string       `json:"type"`
	Message *sseMessage  `json:"message"`
	Usage   *tokenUsage  `json:"usage"`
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
