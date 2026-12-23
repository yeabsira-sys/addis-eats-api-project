package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/auth"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/jobs"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/notify"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/order"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/storage"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/stream"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/user"
)

type application struct {
	config   config
	logger   *slog.Logger
	dishes   menu.DishReader
	orders   order.Store
	users    user.Store
	tokens   *auth.TokenService
	limiter  *rateLimiter
	files    storage.Store
	notifier notify.Notifier
	hub      *stream.Hub
	tickets  *stream.TicketStore
	pool     *jobs.Pool
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		// Configuration fails loudly, naming the missing or invalid variable.
		slog.Error("configuration error", "err", err)
		os.Exit(1)
	}

	var handler slog.Handler
	if cfg.env == "development" {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	} else {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	logger := slog.New(handler)

	var notifier notify.Notifier
	smtpNotifier, err := notify.NewSMTPNotifier(cfg.smtp.host, cfg.smtp.port, cfg.smtp.user, cfg.smtp.pass, cfg.smtp.sender, logger)
	if err != nil {
		logger.Warn("failed to initialize SMTP notifier, falling back to LogNotifier", "err", err)
		notifier = notify.NewLogNotifier(logger)
	} else {
		notifier = smtpNotifier
	}

	// Composition root: every dependency is constructed here, once.
	app := &application{
		config:   cfg,
		logger:   logger,
		dishes:   menu.NewMemoryStore(),
		orders:   order.NewMemoryStore(),
		users:    user.NewMemoryStore(),
		tokens:   auth.NewTokenService(cfg.jwtSecret),
		limiter:  newRateLimiter(),
		files:    storage.NewLocalStore(cfg.uploadDir),
		notifier: notifier,
		hub:      stream.NewHub(),
		tickets:  stream.NewTicketStore(),
		pool:     jobs.New(cfg.workers, cfg.queueSize, logger),
	}

	srv := &http.Server{
		Addr:         cfg.addr,
		Handler:      app.routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

	shutdownError := make(chan error, 1)

	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
		s := <-quit

		logger.Info("shutting down server", "signal", s.String())

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			shutdownError <- err
			return
		}

		logger.Info("completing background tasks...")
		if err := app.pool.Shutdown(ctx); err != nil {
			shutdownError <- err
			return
		}
		shutdownError <- nil
	}()

	logger.Info(
		"starting server",
		"addr", cfg.addr,
		"env", cfg.env,
		"version", "1.0.0",
		"upload_dir", cfg.uploadDir,
		"ai_enabled", cfg.ai.enabled,
	)

	err = srv.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server startup failed", "err", err)
		os.Exit(1)
	}

	err = <-shutdownError
	if err != nil {
		logger.Error("server shutdown failed", "err", err)
		os.Exit(1)
	}

	logger.Info("server stopped gracefully")
}
