package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"

	"github.com/HafidzEvermos/claude-code-proxy/internal/config"
	"github.com/HafidzEvermos/claude-code-proxy/internal/database"
	"github.com/HafidzEvermos/claude-code-proxy/internal/handler"
	"github.com/HafidzEvermos/claude-code-proxy/internal/repository"
	"github.com/HafidzEvermos/claude-code-proxy/internal/service"
)

func main() {
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		slog.Error("open db", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.PingContext(context.Background()); err != nil {
		slog.Error("ping db", "err", err)
		os.Exit(1)
	}

	if err := database.RunMigrations(db, cfg.DBSchema); err != nil {
		slog.Error("run migrations", "err", err)
		os.Exit(1)
	}

	// Repositories
	userRepo := repository.NewUserRepository(db, cfg.DBSchema)
	usageRepo := repository.NewUsageLogRepository(db, cfg.DBSchema)

	// Services
	authSvc := service.NewAuthService(userRepo)
	usageSvc := service.NewUsageService(usageRepo)

	// Handlers
	proxyHandler := handler.NewProxyHandler(authSvc, usageSvc, cfg.AnthropicAPIKey, cfg.AnthropicBaseURL)
	adminHandler := handler.NewAdminHandler(authSvc, usageSvc, cfg.AdminToken)
	meHandler, err := handler.NewMeHandler(authSvc, usageRepo)
	if err != nil {
		slog.Error("init me handler", "err", err)
		os.Exit(1)
	}

	// Proxy server: routes /me* to MeHandler, everything else to proxy.
	proxyMux := http.NewServeMux()
	proxyMux.Handle("/me", meHandler)
	proxyMux.Handle("/me/", meHandler)
	proxyMux.Handle("/", proxyHandler)

	proxySrv := &http.Server{
		Addr:    fmt.Sprintf(":%s", cfg.ServerPort),
		Handler: withRequestID(proxyMux),
	}

	// Admin server (separate port)
	adminMux := http.NewServeMux()
	adminMux.Handle("/admin/", adminHandler)
	adminMux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	})
	adminSrv := &http.Server{
		Addr:    fmt.Sprintf(":%s", cfg.AdminPort),
		Handler: adminMux,
	}

	go func() {
		slog.Info("proxy server starting", "port", cfg.ServerPort)
		if err := proxySrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("proxy server error", "err", err)
			os.Exit(1)
		}
	}()

	go func() {
		slog.Info("admin server starting", "port", cfg.AdminPort)
		if err := adminSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("admin server error", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	proxySrv.Shutdown(ctx)
	adminSrv.Shutdown(ctx)
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if rid == "" {
			rid = fmt.Sprintf("%d", time.Now().UnixNano())
		}
		w.Header().Set("X-Proxy-Request-Id", rid)
		slog.Info("request", "method", r.Method, "path", r.URL.Path, "request_id", rid)
		next.ServeHTTP(w, r)
	})
}
