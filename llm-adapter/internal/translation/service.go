// Package translation traduce lotes de textos delegando una llamada por texto al
// proveedor y compartiendo el semáforo global con inference.Service.
package translation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/provider"
)

// ErrorInvalidOutput es el código de error por ítem cuando el modelo responde algo ilegible o vacío.
const ErrorInvalidOutput = "invalid_output"

// Result es un ítem en la respuesta de POST /v1/translate.
type Result struct {
	ID    string  `json:"id"`
	Text  *string `json:"text"`
	Error *string `json:"error"`
}

// Stats resume métricas del pedido para logs estructurados.
type Stats struct {
	Calls      int
	Invalid    int
	Unreadable int
}

// Service orquesta traducciones concurrentes acotadas por el semáforo global compartido.
type Service struct {
	provider provider.TranslationProvider
	sem      *concurrency.Semaphore
	timeout  time.Duration
	logger   *slog.Logger
}

// New construye el servicio compartiendo el semáforo global sem.
func New(p provider.TranslationProvider, sem *concurrency.Semaphore, timeout time.Duration, logger *slog.Logger) *Service {
	if sem == nil {
		sem = concurrency.NewSemaphore(1)
	}
	return &Service{
		provider: p,
		sem:      sem,
		timeout:  timeout,
		logger:   logger,
	}
}

func invalidResult(id string) Result {
	code := ErrorInvalidOutput
	return Result{ID: id, Error: &code}
}

// Translate traduce todos los ítems en paralelo (limitados por sem) devolviendo los
// resultados en el mismo orden de entrada.
func (s *Service) Translate(ctx context.Context, targetLang string, items []provider.TranslationItem) ([]Result, Stats, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make([]Result, len(items))
	itemStats := make([]Stats, len(items))

	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
	)
	for i, item := range items {
		wg.Add(1)
		go func(idx int, it provider.TranslationItem) {
			defer wg.Done()
			res, st, err := s.safeCall(ctx, idx, targetLang, it)
			results[idx] = res
			itemStats[idx] = st
			if err != nil {
				once.Do(func() {
					firstErr = err
					cancel()
				})
			}
		}(i, item)
	}
	wg.Wait()

	var total Stats
	for _, st := range itemStats {
		total.Calls += st.Calls
		total.Invalid += st.Invalid
		total.Unreadable += st.Unreadable
	}
	if firstErr != nil {
		return nil, total, firstErr
	}
	return results, total, nil
}

func (s *Service) safeCall(ctx context.Context, idx int, targetLang string, item provider.TranslationItem) (res Result, st Stats, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("panic en traducción %d: %v", idx, value)
		}
	}()
	return s.callOne(ctx, idx, targetLang, item)
}

func (s *Service) callOne(ctx context.Context, idx int, targetLang string, item provider.TranslationItem) (Result, Stats, error) {
	if err := s.sem.Acquire(ctx); err != nil {
		return Result{}, Stats{}, err
	}
	defer s.sem.Release()

	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	st := Stats{Calls: 1}
	translated, err := s.provider.Translate(callCtx, targetLang, item)
	switch {
	case errors.Is(err, provider.ErrUnreadable):
		if s.logger != nil {
			s.logger.Warn("respuesta de traducción ilegible: el ítem vuelve inválido",
				"item_idx", idx, "target_lang", targetLang, "err", err.Error())
		}
		st.Unreadable = 1
		st.Invalid = 1
		return invalidResult(item.ID), st, nil
	case err != nil:
		return Result{}, st, err
	}

	clean := strings.TrimSpace(translated)
	if clean == "" {
		st.Invalid = 1
		return invalidResult(item.ID), st, nil
	}
	return Result{ID: item.ID, Text: &clean}, st, nil
}
