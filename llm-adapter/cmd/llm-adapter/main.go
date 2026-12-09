// Comando llm-adapter: el servicio HTTP del puerto 8000 (spec §3, plan §3).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // la imagen alpine no trae zonas horarias y la cuota diaria usa America/Los_Angeles

	"dcic-flix26/llm-adapter/internal/chat"
	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/config"
	"dcic-flix26/llm-adapter/internal/httpapi"
	"dcic-flix26/llm-adapter/internal/inference"
	"dcic-flix26/llm-adapter/internal/logging"
	"dcic-flix26/llm-adapter/internal/provider"
	"dcic-flix26/llm-adapter/internal/remotegate"
	"dcic-flix26/llm-adapter/internal/translation"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "consulta GET /health local y termina")
	flag.Parse()
	if *healthcheck {
		os.Exit(runHealthcheck())
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	code := run(ctx, os.LookupEnv, os.Stdout, fmt.Sprintf(":%d", config.Port))
	stop()
	os.Exit(code)
}

// run arranca el servicio y lo apaga cuando se cancela ctx. Devuelve el código de salida.
func run(ctx context.Context, lookup func(string) (string, bool), out io.Writer, addr string) int {
	logger := logging.New(out)
	cfg, err := config.LoadFromLookup(lookup)
	if err != nil {
		logger.Error("configuración inválida", "err", err.Error())
		return 1
	}

	var (
		inferProv  provider.Provider            = provider.Fake{}
		transProv  provider.TranslationProvider = provider.Fake{}
		chatProv   provider.ChatProvider        = provider.Fake{}
		chatModel  string                       = "fake"
		isFakeChat bool                         = true
	)
	if cfg.Provider == config.ProviderOpenAI {
		isFakeChat = false
		chatModel = cfg.Model
		inferOpenAI := provider.NewOpenAI(cfg.BaseURL, cfg.Model, cfg.MaxConcurrency)
		inferProv = inferOpenAI
		chatProv = inferOpenAI
		if cfg.TranslationModel == cfg.Model {
			transProv = inferOpenAI
		} else {
			transProv = provider.NewOpenAI(cfg.BaseURL, cfg.TranslationModel, cfg.MaxConcurrency)
		}
	}
	sem := concurrency.NewSemaphore(cfg.MaxConcurrency)
	service := inference.NewWithSemaphore(inferProv, cfg.ItemsPerCall, sem, cfg.Timeout, logger)
	transService := translation.New(transProv, sem, cfg.Timeout, logger)
	chatService := chat.New(chatProv, chatModel, sem, cfg.Timeout, isFakeChat, logger)
	if cfg.RemoteEnabled() {
		gate := remotegate.New(cfg.RemoteDailyLimit, cfg.RemoteRPM, logger)
		remote := provider.NewGemini(cfg.RemoteBaseURL, cfg.RemoteModel, cfg.RemoteAPIKey)
		service.EnableRemoteWithGate(remote, cfg.RemoteTimeout, gate)
		chatService.EnableRemote(remote, cfg.RemoteModel, cfg.RemoteTimeout, gate)
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           httpapi.NewRouterWithChat(service, transService, chatService, cfg.BatchSize, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Sin WriteTimeout: cortaría pedidos legítimos que esperan su turno (plan §3).
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	logger.Info("llm-adapter escuchando", "port", config.Port, "provider", cfg.Provider,
		"model", cfg.Model, "translation_model", cfg.TranslationModel, "batch_size", cfg.BatchSize,
		"items_per_call", cfg.ItemsPerCall, "max_concurrency", cfg.MaxConcurrency,
		"timeout_s", int(cfg.Timeout.Seconds()),
		"remote_enabled", cfg.RemoteEnabled(), "remote_model", cfg.RemoteModel,
		"remote_timeout_s", int(cfg.RemoteTimeout.Seconds()),
		"daily_limit", cfg.RemoteDailyLimit, "rpm", cfg.RemoteRPM)
	if cfg.Provider == config.ProviderOpenAI {
		go warmUp(ctx, service, cfg.RetryMaxBackoff, logger)
	}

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
		logger.Info("señal de apagado recibida")
	case err := <-serverErr:
		if err != nil {
			logger.Error("el servidor HTTP falló", "err", err.Error())
			exitCode = 1
		}
	}
	stop()

	// Espera a los pedidos en curso: una llamada al modelo puede tardar hasta el timeout.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Timeout+5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("error al apagar el servidor HTTP", "err", err.Error())
	}
	logger.Info("llm-adapter detenido")
	return exitCode
}

// warmUp hace que Ollama cargue el modelo antes del primer pedido del sanitizer (spec
// R2). Reintenta mientras Ollama no esté disponible; /health no depende de esto (S3).
func warmUp(ctx context.Context, service *inference.Service, maxBackoff time.Duration, logger *slog.Logger) {
	backoff := time.Second
	for {
		start := time.Now()
		// InferLocal: el calentamiento es de ollama y no debe gastar cuota del remoto.
		_, _, err := service.InferLocal(ctx, []provider.Item{{ID: "warm-up", Text: "A great movie."}})
		switch {
		case err == nil:
			logger.Info("modelo cargado", "duration_ms", time.Since(start).Milliseconds())
			return
		case ctx.Err() != nil:
			return
		case !errors.Is(err, provider.ErrUnavailable):
			logger.Error("el modelo rechazó el pedido de calentamiento", "err", err.Error())
			return
		}
		logger.Info("el modelo todavía no responde; se reintenta el calentamiento",
			"retry_in_s", backoff.Seconds(), "err", err.Error())
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func runHealthcheck() int {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", config.Port))
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
