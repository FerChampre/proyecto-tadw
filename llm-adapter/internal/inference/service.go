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
	"dcic-flix26/llm-adapter/internal/remotegate"
)

// Stats resume un pedido para el log (spec §8).
type Stats struct {
	Calls       int // llamadas al modelo local
	RemoteCalls int // llamadas al modelo remoto (0 o 1 por pedido)
	LocalItems  int // ítems resueltos por el modelo local, sea por respaldo o porque el remoto no estaba disponible
	Invalid     int // ítems con invalid_output
	Truncated   int // justificaciones recortadas
	Unreadable  int // llamadas cuya respuesta no se pudo interpretar
}

// Service es compartido por todos los pedidos: el semáforo es global (spec A9).
type Service struct {
	provider     provider.Provider
	itemsPerCall int
	timeout      time.Duration
	sem          *concurrency.Semaphore
	logger       *slog.Logger

	// Modelo remoto (opcional, ver EnableRemote). Si remote es nil, todo va al local.
	remote        provider.Provider
	remoteTimeout time.Duration
	gate          *remotegate.Gate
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

// EnableRemote activa el modelo remoto: Infer lo llama primero, con una sola llamada por
// pedido, y usa el modelo local como respaldo. dailyLimit son los pedidos por día y rpm
// los pedidos por minuto que se le mandan como máximo.
func (s *Service) EnableRemote(p provider.Provider, timeout time.Duration, dailyLimit, rpm int) {
	s.EnableRemoteWithGate(p, timeout, remotegate.New(dailyLimit, rpm, s.logger))
}

// EnableRemoteWithGate activa el modelo remoto compartiendo un Gate existente.
func (s *Service) EnableRemoteWithGate(p provider.Provider, timeout time.Duration, gate *remotegate.Gate) {
	s.remote = p
	s.remoteTimeout = timeout
	s.gate = gate
}

// Infer devuelve un resultado por ítem, en el mismo orden (spec §4.2).
//
// Con el modelo remoto activo, intenta primero con él: una sola llamada con todo el
// pedido, que no usa el semáforo (es de los slots de ollama). Si el remoto falla, no
// está disponible o ya no tiene cuota, el pedido completo va a InferLocal; si responde
// pero algunos ítems vuelven inválidos, solo esos van a InferLocal.
//
// invalid_output es solo para lo que un modelo respondió y no sirve. Si no queda ningún
// modelo que pueda responder un ítem, el pedido completo falla, aunque el remoto haya
// resuelto los demás: el sanitizer reintenta un 503, pero elimina una reseña con
// invalid_output (06 §3 regla 8).
//
// Errores: provider.ErrUnavailable (el pedido es 503), provider.ErrConfig (500) o el
// error del contexto si el pedido se canceló desde afuera.
func (s *Service) Infer(ctx context.Context, items []provider.Item) ([]Result, Stats, error) {
	if s.remote == nil || s.gate == nil {
		return s.InferLocal(ctx, items)
	}
	allowed, err := s.gate.Acquire(ctx)
	if err != nil {
		return nil, Stats{}, err
	}
	if !allowed {
		return s.inferLocalOnly(ctx, items)
	}

	results, stats, err := s.inferRemote(ctx, items)
	if err != nil {
		if ctx.Err() != nil {
			return nil, stats, ctx.Err() // lo canceló el cliente: sin respaldo
		}
		s.logger.Warn("el modelo remoto falló: el pedido va al modelo local", "items", len(items), "err", err.Error())
		s.gate.Failure(err)
		local, localStats, localErr := s.inferLocalOnly(ctx, items)
		localStats.RemoteCalls = stats.RemoteCalls
		return local, localStats, localErr
	}

	// Los ítems que el remoto devolvió inválidos se reintentan en el modelo local.
	var retry []int
	for i, result := range results {
		if result.Error != nil {
			retry = append(retry, i)
		}
	}
	if len(retry) == 0 {
		return results, stats, nil
	}
	retryItems := make([]provider.Item, len(retry))
	for j, i := range retry {
		retryItems[j] = items[i]
	}
	local, localStats, localErr := s.InferLocal(ctx, retryItems)
	stats.Calls += localStats.Calls
	stats.Truncated += localStats.Truncated
	stats.Unreadable += localStats.Unreadable
	stats.LocalItems = len(retry)
	if localErr != nil {
		if ctx.Err() != nil {
			return nil, stats, ctx.Err()
		}
		// Sin el modelo local, ningún modelo puede resolver estos ítems. Eso es falta de
		// disponibilidad, no una salida inválida: el pedido completo falla (503, o 500 si
		// es configuración) para que el sanitizer lo reintente en vez de eliminar las
		// reseñas. Las notas que ya dio el remoto se descartan.
		return nil, stats, localErr
	}
	for j, i := range retry {
		results[i] = local[j]
	}
	stats.Invalid = stats.Invalid - len(retry) + localStats.Invalid
	return results, stats, nil
}

// inferLocalOnly resuelve el pedido completo en el modelo local y lo anota en Stats.
func (s *Service) inferLocalOnly(ctx context.Context, items []provider.Item) ([]Result, Stats, error) {
	results, stats, err := s.InferLocal(ctx, items)
	stats.LocalItems = len(items)
	return results, stats, err
}

// inferRemote hace la llamada al modelo remoto con todo el pedido y valida cada salida.
func (s *Service) inferRemote(ctx context.Context, items []provider.Item) (results []Result, stats Stats, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("panic en la llamada al modelo remoto: %v", value)
		}
	}()
	callCtx, cancel := context.WithTimeout(ctx, s.remoteTimeout)
	defer cancel()
	stats.RemoteCalls = 1
	outputs, err := s.remote.Infer(callCtx, items)
	if err != nil {
		return nil, stats, err
	}
	if len(outputs) != len(items) {
		return nil, stats, errors.Join(provider.ErrConfig, errors.New("el proveedor remoto devolvió otra cantidad de salidas"))
	}
	results = make([]Result, len(items))
	for i, item := range items {
		result, truncated := validate(item.ID, outputs[i])
		results[i] = result
		if result.Error != nil {
			stats.Invalid++
		}
		if truncated {
			stats.Truncated++
		}
	}
	return results, stats, nil
}

// InferLocal resuelve el pedido solo con el modelo local: lo divide en llamadas de
// itemsPerCall ítems, limitadas por el semáforo global. Devuelve un resultado por ítem,
// en el mismo orden (spec §4.2).
//
// Errores: provider.ErrUnavailable (el pedido es 503), provider.ErrConfig (500) o el
// error del contexto si el pedido se canceló desde afuera.
func (s *Service) InferLocal(ctx context.Context, items []provider.Item) ([]Result, Stats, error) {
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
