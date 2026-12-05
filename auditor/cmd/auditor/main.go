package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"dcic-flix26/auditor/internal/config"
	"dcic-flix26/auditor/internal/httpapi"
	"dcic-flix26/auditor/internal/logging"
	"dcic-flix26/auditor/internal/messaging"
	"dcic-flix26/auditor/internal/repository"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /health endpoint and exit")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	logger := logging.New(os.Stdout)

	appConfig, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "err", err.Error())
		os.Exit(1)
	}

	repo, err := repository.NewMongoRepository(appConfig.MongoURI, appConfig.MongoDatabase, appConfig.MongoTimeout, logger)
	if err != nil {
		logger.Error("failed to initialize mongodb client", "err", err.Error())
		os.Exit(1)
	}

	processor := messaging.NewChangeProcessor(repo, appConfig.RetryMaxBackoff, logger)

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", appConfig.Port),
		Handler:           httpapi.NewRouter(repo, logger),
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var workerGroup sync.WaitGroup
	workerGroup.Add(2)
	go func() {
		defer workerGroup.Done()
		repo.RunIndexInitializer(ctx, appConfig.RetryMaxBackoff, logger)
	}()
	go func() {
		defer workerGroup.Done()
		messaging.RunConsumer(ctx, appConfig.RabbitMQURI, appConfig.RabbitMQTimeout, appConfig.RetryMaxBackoff, processor, logger)
	}()

	httpErrCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "port", appConfig.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			httpErrCh <- err
			return
		}
		httpErrCh <- nil
	}()

	exitCode := 0
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-httpErrCh:
		if err != nil {
			logger.Error("http server failed", "err", err.Error())
			exitCode = 1
		}
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown error", "err", err.Error())
	}

	stop()
	workerGroup.Wait()

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer closeCancel()
	if err := repo.Close(closeCtx); err != nil {
		logger.Error("mongodb disconnect error", "err", err.Error())
	}

	logger.Info("auditor stopped")
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func runHealthcheck() int {
	port, err := config.PortFromEnv()
	if err != nil {
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return 1
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
