package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dcic-flix26/translator/internal/cache"
	"dcic-flix26/translator/internal/client"
	"dcic-flix26/translator/internal/config"
	"dcic-flix26/translator/internal/httpapi"
	"dcic-flix26/translator/internal/logging"
	"dcic-flix26/translator/internal/translation"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /health endpoint and exit")
	flag.Parse()
	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	code := run(ctx, os.LookupEnv, os.Stdout, "")
	stop()
	os.Exit(code)
}

func run(ctx context.Context, lookup func(string) (string, bool), out io.Writer, addrOverride string) int {
	logger := logging.New(out)
	cfg, err := config.LoadFromLookup(lookup)
	if err != nil {
		logger.Error("configuración inválida", "err", err.Error())
		return 1
	}

	var store cache.Store
	sqliteStore, err := cache.OpenSQLite(cfg.CacheDBPath, cfg.CacheMaxEntries, logger)
	if err != nil {
		logger.Warn("no se pudo abrir la caché SQLite; se opera sin caché persistente", "path", cfg.CacheDBPath, "err", err.Error())
	} else {
		store = sqliteStore
		defer func() {
			if closeErr := sqliteStore.Close(); closeErr != nil {
				logger.Warn("error cerrando caché SQLite", "err", closeErr.Error())
			}
		}()
	}

	llmClient := client.NewLLMAdapterClient(cfg.LLMAdapterURL, cfg.LLMAdapterTimeout)
	svcCtx, cancelSvc := context.WithCancel(ctx)
	defer cancelSvc()

	svc := translation.New(store, llmClient, cfg.LLMBatchSize, cfg.LLMAdapterTimeout, logger).
		WithLifecycleContext(svcCtx)

	addr := addrOverride
	if addr == "" {
		addr = fmt.Sprintf(":%d", cfg.Port)
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           httpapi.NewRouter(svc, cfg.TranslationMaxItems, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	logger.Info("translator escuchando",
		"port", cfg.Port,
		"llm_adapter_url", cfg.LLMAdapterURL,
		"llm_batch_size", cfg.LLMBatchSize,
		"max_items", cfg.TranslationMaxItems,
		"cache_db_path", cfg.CacheDBPath,
		"cache_max_entries", cfg.CacheMaxEntries,
	)

	errCh := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		close(errCh)
	}()

	exitCode := 0
	select {
	case <-ctx.Done():
		logger.Info("señal de apagado recibida")
	case err := <-errCh:
		if err != nil {
			logger.Error("el servidor HTTP falló", "err", err.Error())
			exitCode = 1
		}
	}

	cancelSvc()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("error al apagar el servidor HTTP", "err", err.Error())
	}
	svc.Wait()
	logger.Info("translator detenido")
	return exitCode
}

func runHealthcheck() int {
	port, err := config.PortFromEnv()
	if err != nil {
		return 1
	}
	httpClient := http.Client{Timeout: 2 * time.Second}
	resp, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
