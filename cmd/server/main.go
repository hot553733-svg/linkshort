// Команда server запускает сервис сокращения ссылок.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/student/linkshort/internal/api"
	"github.com/student/linkshort/internal/broker"
	"github.com/student/linkshort/internal/config"
	"github.com/student/linkshort/internal/fileio"
	"github.com/student/linkshort/internal/service"
	"github.com/student/linkshort/internal/storage"
	"github.com/student/linkshort/internal/worker"
)

func main() {
	seed := flag.String("seed", "", "путь к текстовому файлу со ссылками (по одной на строку) для начального импорта")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, *seed, log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config, seedPath string, log *slog.Logger) error {
	store, err := storage.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}

	rb, err := broker.Connect(ctx, cfg.RabbitURL)
	if err != nil {
		return err
	}
	defer rb.Close()

	visitLog, err := fileio.OpenVisitLog(cfg.VisitLogPath)
	if err != nil {
		return err
	}
	defer visitLog.Close()

	svc := service.New(store)

	if seedPath != "" {
		urls, err := fileio.ReadURLsFromTXT(seedPath)
		if err != nil {
			return err
		}
		n := 0
		for _, u := range urls {
			if _, err := svc.Shorten(ctx, u, ""); err != nil {
				log.Warn("seed: skipped", "url", u, "err", err)
				continue
			}
			n++
		}
		log.Info("seed finished", "imported", n, "total", len(urls))
	}

	deliveries, err := rb.Consume()
	if err != nil {
		return err
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		worker.Run(workerCtx, cfg.Workers, deliveries, store, visitLog)
	}()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.NewRouter(svc, rb, cfg.BaseURL, log),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	log.Info("server started", "addr", cfg.HTTPAddr)

	var serveErr error
	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	cancelWorkers()
	wg.Wait()
	return serveErr
}
