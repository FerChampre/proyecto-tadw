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
	"strconv"
	"syscall"
	"time"

	"dcic-flix26/chatbot/internal/chat"
	"dcic-flix26/chatbot/internal/clients"
	"dcic-flix26/chatbot/internal/config"
	"dcic-flix26/chatbot/internal/httpapi"
	"dcic-flix26/chatbot/internal/logging"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /health and exit")
	flag.Parse()
	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	code := run(ctx, os.LookupEnv, os.Stdout)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, lookup func(string) (string, bool), out io.Writer) int {
	logger := logging.New(out)
	cfg, err := config.LoadFromLookup(lookup)
	if err != nil {
		logger.Error("invalid chatbot configuration", "err", err.Error())
		return 1
	}

	catalogClient := clients.NewHTTPCatalogClient(cfg.CatalogAPIURL, cfg.CatalogAPITimeout)
	recommenderClient := clients.NewHTTPRecommenderClient(cfg.RecommenderURL, cfg.RecommenderTimeout)
	llmClient := clients.NewHTTPLLMAdapterClient(cfg.LLMAdapterURL, cfg.LLMAdapterTimeout)
	chatService := chat.New(catalogClient, recommenderClient, llmClient, logger)

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           httpapi.NewRouter(chatService, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	logger.Info("chatbot listening",
		"port", cfg.Port,
		"catalog_api_url", cfg.CatalogAPIURL,
		"recommender_url", cfg.RecommenderURL,
		"llm_adapter_url", cfg.LLMAdapterURL,
		"llm_adapter_timeout_s", int(cfg.LLMAdapterTimeout.Seconds()),
	)

	serverErr := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	exitCode := 0
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-serverErr:
		if err != nil {
			logger.Error("http server failed", "err", err.Error())
			exitCode = 1
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown error", "err", err.Error())
	}
	logger.Info("chatbot stopped")
	return exitCode
}

func runHealthcheck() int {
	port := 8000
	if raw := os.Getenv("PORT"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 65535 {
			port = parsed
		}
	}
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
