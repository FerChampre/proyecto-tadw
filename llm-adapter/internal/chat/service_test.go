package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/provider"
	"dcic-flix26/llm-adapter/internal/remotegate"
)

type stubChatProvider struct {
	calls atomic.Int32
	fn    func(ctx context.Context, req provider.ChatRequest) (string, error)
}

func (s *stubChatProvider) Chat(ctx context.Context, req provider.ChatRequest) (string, error) {
	s.calls.Add(1)
	if s.fn != nil {
		return s.fn(ctx, req)
	}
	return "respuesta local", nil
}

func TestChatUsaGeminiComoPrimarioSinTocarLocal(t *testing.T) {
	local := &stubChatProvider{}
	remote := &stubChatProvider{fn: func(_ context.Context, _ provider.ChatRequest) (string, error) {
		return "respuesta gemini", nil
	}}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	gate := remotegate.New(100, 600, logger)

	svc := New(local, "qwen2.5:0.5b", concurrency.NewSemaphore(2), time.Second, false, logger)
	svc.EnableRemote(remote, "gemini-3.5-flash-lite", time.Second, gate)

	res, stats, err := svc.Chat(context.Background(), provider.ChatRequest{
		System:   "sys",
		Messages: []provider.ChatMessage{{Role: "user", Content: "hola"}},
	})
	if err != nil {
		t.Fatalf("Chat err: %v", err)
	}
	if res.Content != "respuesta gemini" || res.Provider != "remote" || res.Model != "gemini-3.5-flash-lite" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if stats.RemoteCalls != 1 || stats.Calls != 0 || stats.Fallback {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if local.calls.Load() != 0 || remote.calls.Load() != 1 || gate.Used() != 1 {
		t.Fatalf("unexpected counts local=%d remote=%d gate=%d", local.calls.Load(), remote.calls.Load(), gate.Used())
	}
}

func TestChatFallbackAutomaticoALocalCuandoGeminiFalla(t *testing.T) {
	local := &stubChatProvider{fn: func(_ context.Context, _ provider.ChatRequest) (string, error) {
		return "respuesta ollama", nil
	}}
	remote := &stubChatProvider{fn: func(_ context.Context, _ provider.ChatRequest) (string, error) {
		return "", fmt.Errorf("%w: 503", provider.ErrUnavailable)
	}}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	gate := remotegate.New(100, 600, logger)

	svc := New(local, "qwen2.5:0.5b", concurrency.NewSemaphore(1), time.Second, false, logger)
	svc.EnableRemote(remote, "gemini-3.5-flash-lite", time.Second, gate)

	res, stats, err := svc.Chat(context.Background(), provider.ChatRequest{
		Messages: []provider.ChatMessage{{Role: "user", Content: "hola"}},
	})
	if err != nil {
		t.Fatalf("Chat fallback err: %v", err)
	}
	if res.Content != "respuesta ollama" || res.Provider != "local" || res.Model != "qwen2.5:0.5b" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if stats.RemoteCalls != 1 || stats.Calls != 1 || !stats.Fallback {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// El segundo pedido ve el gate pausado y va directo al local sin llamar al remoto.
	res2, stats2, err := svc.Chat(context.Background(), provider.ChatRequest{
		Messages: []provider.ChatMessage{{Role: "user", Content: "hola de nuevo"}},
	})
	if err != nil || res2.Provider != "local" || stats2.RemoteCalls != 0 || !stats2.Fallback {
		t.Fatalf("second call unexpected: res=%+v stats=%+v err=%v", res2, stats2, err)
	}
	if remote.calls.Load() != 1 {
		t.Fatalf("remote should be paused, got calls=%d", remote.calls.Load())
	}
}

func TestChatModoFakeDeterminista(t *testing.T) {
	svc := New(provider.Fake{}, "fake", concurrency.NewSemaphore(1), time.Second, true, nil)
	res, stats, err := svc.Chat(context.Background(), provider.ChatRequest{
		Messages: []provider.ChatMessage{{Role: "user", Content: "hola"}},
	})
	if err != nil {
		t.Fatalf("Chat fake err: %v", err)
	}
	if res.Provider != "fake" || res.Model != "fake" || res.Content == "" || stats.Calls != 1 {
		t.Fatalf("unexpected fake response: res=%+v stats=%+v", res, stats)
	}
}

func TestChatSinLocalDisponibleDevuelveErrUnavailable(t *testing.T) {
	local := &stubChatProvider{fn: func(_ context.Context, _ provider.ChatRequest) (string, error) {
		return "", fmt.Errorf("%w: ollama caido", provider.ErrUnavailable)
	}}
	svc := New(local, "qwen2.5:0.5b", concurrency.NewSemaphore(1), time.Second, false, nil)
	_, _, err := svc.Chat(context.Background(), provider.ChatRequest{
		Messages: []provider.ChatMessage{{Role: "user", Content: "hola"}},
	})
	if !errors.Is(err, provider.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
}
