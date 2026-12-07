// Package chat orquesta turnos conversacionales usando el proveedor remoto (Gemini) como
// primario con gate compartido y fallback automático al modelo local bajo el semáforo global.
package chat

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/provider"
	"dcic-flix26/llm-adapter/internal/remotegate"
)

// Stats resume la ejecución de un turno de chat para observabilidad.
type Stats struct {
	RemoteCalls int
	Calls       int
	Fallback    bool
}

// Result contiene el texto generado y metadatos del proveedor que respondió.
type Result struct {
	Content  string `json:"content"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// Service atiende pedidos de chat compartiendo remotegate.Gate y concurrency.Semaphore.
type Service struct {
	local      provider.ChatProvider
	localModel string
	fake       bool
	sem        *concurrency.Semaphore
	timeout    time.Duration
	logger     *slog.Logger

	remote        provider.ChatProvider
	remoteModel   string
	remoteTimeout time.Duration
	gate          *remotegate.Gate
}

// New arma el servicio de chat sobre el semáforo compartido con inferencia y traducción.
func New(
	local provider.ChatProvider,
	localModel string,
	sem *concurrency.Semaphore,
	timeout time.Duration,
	fake bool,
	logger *slog.Logger,
) *Service {
	if sem == nil {
		sem = concurrency.NewSemaphore(1)
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		local:      local,
		localModel: localModel,
		fake:       fake,
		sem:        sem,
		timeout:    timeout,
		logger:     logger,
	}
}

// EnableRemote configura Gemini como proveedor primario reutilizando un Gate compartido.
func (s *Service) EnableRemote(remote provider.ChatProvider, remoteModel string, timeout time.Duration, gate *remotegate.Gate) {
	s.remote = remote
	s.remoteModel = remoteModel
	s.remoteTimeout = timeout
	s.gate = gate
}

// Chat ejecuta el turno conversacional usando el remoto si está habilitado y disponible,
// con fallback automático al modelo local ante errores transitorios o cuota agotada.
func (s *Service) Chat(ctx context.Context, req provider.ChatRequest) (Result, Stats, error) {
	var stats Stats
	if s.remote != nil && s.gate != nil {
		allowed, err := s.gate.Acquire(ctx)
		if err != nil {
			return Result{}, stats, err
		}
		if allowed {
			stats.RemoteCalls = 1
			content, remoteErr := s.chatRemote(ctx, req)
			if remoteErr == nil && strings.TrimSpace(content) != "" {
				return Result{
					Content:  content,
					Provider: "remote",
					Model:    s.remoteModel,
				}, stats, nil
			}
			if ctx.Err() != nil {
				return Result{}, stats, ctx.Err()
			}
			if remoteErr == nil {
				remoteErr = fmt.Errorf("%w: respuesta de chat vacía", provider.ErrUnreadable)
			}
			s.logger.Warn("el modelo remoto falló en chat: el pedido va al modelo local", "err", remoteErr.Error())
			s.gate.Failure(remoteErr)
			stats.Fallback = true
		} else {
			stats.Fallback = true
		}
	}

	res, err := s.chatLocal(ctx, req, &stats)
	return res, stats, err
}

func (s *Service) chatRemote(ctx context.Context, req provider.ChatRequest) (content string, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("panic en chat remoto: %v", value)
		}
	}()
	callCtx, cancel := context.WithTimeout(ctx, s.remoteTimeout)
	defer cancel()
	return s.remote.Chat(callCtx, req)
}

func (s *Service) chatLocal(ctx context.Context, req provider.ChatRequest, stats *Stats) (Result, error) {
	if err := s.sem.Acquire(ctx); err != nil {
		return Result{}, err
	}
	defer s.sem.Release()

	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	stats.Calls = 1

	content, err := s.local.Chat(callCtx, req)
	if err != nil {
		return Result{}, err
	}
	provName := "local"
	if s.fake {
		provName = "fake"
	}
	return Result{
		Content:  content,
		Provider: provName,
		Model:    s.localModel,
	}, nil
}
