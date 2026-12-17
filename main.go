package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"waterlevel/internal/collector"
	"waterlevel/internal/config"
	"waterlevel/internal/httpapi"
	"waterlevel/internal/migration"
	"waterlevel/internal/storage"
)

//go:embed web/index.html
var staticFiles embed.FS

func main() {
	logger := log.New(os.Stdout, "", log.LstdFlags|log.LUTC)
	if len(os.Args) > 1 {
		if err := runCommand(logger, os.Args[1:]); err != nil {
			logger.Printf("command failed: %v", err)
			os.Exit(1)
		}
		return
	}
	if err := runServer(logger); err != nil {
		logger.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}

func runServer(logger *log.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := storage.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()

	waterCollector := &collector.Collector{
		Client: &collector.Client{HTTPClient: &http.Client{
			Timeout: cfg.RequestTimeout,
		}},
		Store:     store,
		SourceURL: cfg.SourceURL,
		StationID: cfg.StationID,
		Interval:  cfg.CollectInterval,
		Logger:    logger,
	}

	var collectorWG sync.WaitGroup
	collectorWG.Add(1)
	go func() {
		defer collectorWG.Done()
		waterCollector.Run(ctx)
	}()

	staticContent, err := fs.Sub(staticFiles, "web")
	if err != nil {
		return err
	}
	handler := httpapi.NewHandler(store, waterCollector, logger, http.FileServer(http.FS(staticContent)))
	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      cfg.RequestTimeout + 10*time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverError := make(chan error, 1)
	go func() {
		logger.Printf("listening on %s", cfg.ListenAddress)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverError <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-serverError:
		stop()
		collectorWG.Wait()
		return err
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	stop()
	shutdownErr := server.Shutdown(shutdownCtx)
	collectorWG.Wait()
	return shutdownErr
}

func runCommand(logger *log.Logger, args []string) error {
	if args[0] != "import-postgres-csv" || len(args) != 2 {
		return fmt.Errorf("usage: waterlevel import-postgres-csv <file.csv|->")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := storage.Open(ctx, config.DatabasePath())
	if err != nil {
		return err
	}
	defer store.Close()

	input := os.Stdin
	if args[1] != "-" {
		input, err = os.Open(args[1])
		if err != nil {
			return err
		}
		defer input.Close()
	}

	result, err := migration.ImportPostgresCSV(ctx, store.DB(), input)
	if err != nil {
		return err
	}
	logger.Printf("import completed: inserted=%d skipped=%d", result.Inserted, result.Skipped)
	return nil
}
