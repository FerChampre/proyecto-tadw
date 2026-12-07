// Package inference reparte cada pedido en llamadas al modelo, limita cuántas hay en
// curso entre todos los pedidos y valida lo que devuelve el modelo (plan §3).
package inference

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"dcic-flix26/llm-adapter/internal/concurrency"
	"dcic-flix26/llm-adapter/internal/provider"
)

// Stats resume un pedido para el log (spec §8).
type Stats struct {
	Calls      int // llamadas al modelo
	Invalid    int // ítems con invalid_output
	Truncated  int // justificaciones recortadas
	Unreadable int // llamadas cuya respuesta no se pudo interpretar
}

// Service es compartido por todos los pedidos: el semáforo es global (spec A9).
type Service struct {
	provider     provider.Provider
	itemsPerCall int
	timeout      time.Duration
	sem          *concurrency.Semaphore
	logger       *slog.Logger
}

// New arma el servicio con un semáforo propio de capacidad maxConcurrency.
func New(p provider.Provider, itemsPerCall, maxConcurrency int, timeout time.Duration, logger *slog.Logger) *Service {
	return NewWithSemaphore(p, itemsPerCall, concurrency.NewSemaphore(maxConcurrency), timeout, logger)
}

// NewWithSemaphore arma el servicio compartiendo el semáforo global con otros servicios.
func NewWithSemaphore(p provider.Provider, itemsPerCall int, sem *concurrency.Semaphore, timeout time.Duration, logger *slog.Logger) *Service {
	if sem == nil {
		sem = concurrency.NewSemaphore(1)
	}
	return &Service{
		provider:     p,
		itemsPerCall: itemsPerCall,
		timeout:      timeout,
		sem:          sem,
		logger:       logger,
	}
}

// Infer devuelve un resultado por ítem, en el mismo orden (spec §4.2).
//
// Errores: provider.ErrUnavailable (el pedido es 503), provider.ErrConfig (500) o el
// error del contexto si el pedido se canceló desde afuera.
func (s *Service) Infer(ctx context.Context, items []provider.Item) ([]Result, Stats, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make([]Result, len(items))
	groups := split(len(items), s.itemsPerCall)
	groupStats := make([]Stats, len(groups))

	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
	)
	for g, span := range groups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stats, err := s.safeCall(ctx, g, items[span.lo:span.hi], results[span.lo:span.hi])
			groupStats[g] = stats
			if err != nil {
				// El primer error decide la respuesta; los demás grupos se cancelan.
				once.Do(func() {
					firstErr = err
					cancel()
				})
			}
		}()
	}
	wg.Wait()

	var total Stats
	for _, st := range groupStats {
		total.Calls += st.Calls
		total.Invalid += st.Invalid
		total.Truncated += st.Truncated
		total.Unreadable += st.Unreadable
	}
	if firstErr != nil {
		return nil, total, firstErr
	}
	return results, total, nil
}

// safeCall convierte un panic del proveedor en un error: fuera de la goroutine del
// pedido, el middleware de httpapi no lo atraparía y terminaría el proceso.
func (s *Service) safeCall(ctx context.Context, group int, items []provider.Item, out []Result) (stats Stats, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("panic en la llamada %d al modelo: %v", group, value)
		}
	}()
	return s.call(ctx, group, items, out)
}

// call hace la llamada de un grupo y escribe sus resultados en out, que es solo de este
// grupo: no hay carreras entre goroutines.
func (s *Service) call(ctx context.Context, group int, items []provider.Item, out []Result) (Stats, error) {
	if err := s.sem.Acquire(ctx); err != nil {
		return Stats{}, err
	}
	defer s.sem.Release()

	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	stats := Stats{Calls: 1}
	outputs, err := s.provider.Infer(callCtx, items)

	switch {
	case errors.Is(err, provider.ErrUnreadable):
		s.logger.Warn("respuesta del modelo ilegible: los ítems de la llamada vuelven inválidos",
			"call", group, "items", len(items), "err", err.Error())
		for i, item := range items {
			out[i] = invalid(item.ID)
		}
		stats.Unreadable = 1
		stats.Invalid = len(items)
		return stats, nil
	case err != nil:
		return stats, err
	case len(outputs) != len(items):
		// Un proveedor siempre devuelve una salida por ítem; si no, es un bug.
		return stats, errors.Join(provider.ErrConfig, errors.New("el proveedor devolvió otra cantidad de salidas"))
	}

	for i, item := range items {
		result, truncated := validate(item.ID, outputs[i])
		out[i] = result
		if result.Error != nil {
			stats.Invalid++
		}
		if truncated {
			stats.Truncated++
		}
	}
	return stats, nil
}

type span struct{ lo, hi int }

// split parte n ítems en grupos consecutivos de a size como máximo.
func split(n, size int) []span {
	spans := make([]span, 0, (n+size-1)/size)
	for lo := 0; lo < n; lo += size {
		spans = append(spans, span{lo, min(lo+size, n)})
	}
	return spans
}
