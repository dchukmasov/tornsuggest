package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"tornsuggest/internal/config"
	"tornsuggest/internal/db"
	"tornsuggest/internal/httpapi"
	"tornsuggest/internal/ratelimit"
	"tornsuggest/internal/schedule"
	"tornsuggest/internal/suggest"
	"tornsuggest/internal/torn"
	"tornsuggest/internal/tornexec"
	"tornsuggest/internal/weav3r"
	"tornsuggest/internal/weav3rexec"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}

	tornLimit := ratelimit.New(database, db.ProviderTorn, cfg.TornRatePerMin, 0, cfg.TornCooldown)
	weavLimit := ratelimit.New(database, db.ProviderWeav, cfg.WeavRatePerMin, cfg.WeavDailyLimit, cfg.WeavCooldown)

	var wg sync.WaitGroup
	start := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}
	start(func() {
		(&schedule.Runner{DB: database, Torn: tornLimit, Weav: weavLimit, Cfg: cfg, Log: log}).Run(ctx)
	})
	start(func() {
		(&tornexec.Executor{
			DB: database, Client: torn.New(cfg.TornAPIKey, cfg.TornHTTPTimeout),
			Limit: tornLimit, Config: cfg, Log: log,
		}).Run(ctx)
	})
	start(func() {
		(&weav3rexec.Executor{
			DB: database, Client: weav3r.New(cfg.WeavHTTPTimeout),
			Limit: weavLimit, Config: cfg, Log: log,
		}).Run(ctx)
	})
	start(func() { (&suggest.Executor{DB: database, Config: cfg, Log: log}).Run(ctx) })

	if err := httpapi.New(cfg, database, log).Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("http", "err", err)
		os.Exit(1)
	}
	wg.Wait()
}
