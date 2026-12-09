package translation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"dcic-flix26/translator/internal/cache"
	"dcic-flix26/translator/internal/client"
)

// Códigos de error por ítem de POST /v1/translate.
const (
	// ErrorInvalidOutput: llm-adapter respondió el lote, pero el texto de ese ítem vino ilegible o vacío.
	ErrorInvalidOutput = "invalid_output"
	// ErrorUnavailable: el lote del ítem no se resolvió por indisponibilidad de llm-adapter
	// (timeout, 503/5xx, conexión o apagado del servicio).
	ErrorUnavailable = "unavailable"
	// ErrorInternal: el lote del ítem falló por rechazo de configuración de llm-adapter o por un fallo inesperado.
	ErrorInternal = "internal_error"
)

var supportedLanguages = map[string]struct{}{
	"en": {},
	"es": {},
}

// ValidLang reporta si lang pertenece a la suite cerrada soportada.
func ValidLang(lang string) bool {
	_, ok := supportedLanguages[lang]
	return ok
}

// InputItem es un texto recibido en POST /v1/translate.
type InputItem struct {
	ID            string
	Text          string
	PreserveTerms []string
}

// OutputItem es un elemento de la respuesta ordenada de POST /v1/translate.
type OutputItem struct {
	ID     string  `json:"id"`
	Text   *string `json:"text"`
	Cached bool    `json:"cached"`
	Error  *string `json:"error"`
}

// Stats resume métricas del pedido sin exponer textos originales.
type Stats struct {
	CacheHits   int
	CacheMisses int
	Deduped     int
	// Invalid cuenta los ítems con invalid_output.
	Invalid int
	// Failed cuenta los ítems cuyo lote hacia llm-adapter falló (unavailable / internal_error).
	Failed int
}

type inflightEntry struct {
	done   chan struct{}
	text   *string
	errMsg *string
	err    error
}

type resolvedKey struct {
	text   *string
	cached bool
	errMsg *string
	// failed indica que errMsg viene de un lote fallido y no de un invalid_output.
	failed bool
}

type fetchItem struct {
	key           string
	text          string
	preserveTerms []string
	entry         *inflightEntry
}

type waitItem struct {
	key   string
	entry *inflightEntry
}

// Service coordina bypass de inglés, caché SQLite, deduplicación intra-lote y concurrencia.
type Service struct {
	store        cache.Store
	client       client.LLMAdapterClient
	llmBatchSize int
	llmTimeout   time.Duration
	logger       *slog.Logger
	serviceCtx   context.Context

	mu       sync.Mutex
	inflight map[string]*inflightEntry
	wg       sync.WaitGroup
}

// New construye el servicio de traducción. store puede ser nil si la caché arrancó degradada.
func New(store cache.Store, llmClient client.LLMAdapterClient, llmBatchSize int, llmTimeout time.Duration, logger *slog.Logger) *Service {
	if llmBatchSize < 1 {
		llmBatchSize = 1
	}
	return &Service{
		store:        store,
		client:       llmClient,
		llmBatchSize: llmBatchSize,
		llmTimeout:   llmTimeout,
		logger:       logger,
		serviceCtx:   context.Background(),
		inflight:     make(map[string]*inflightEntry),
	}
}

// WithLifecycleContext vincula la cancelación de apagado global del servicio sin abortar
// traducciones compartidas por cancelación de un solo cliente.
func (s *Service) WithLifecycleContext(ctx context.Context) *Service {
	if ctx != nil {
		s.serviceCtx = ctx
	}
	return s
}

// Wait espera a que finalicen todos los lotes de traducción lanzados en segundo plano.
func (s *Service) Wait() {
	s.wg.Wait()
}

// Translate traduce los ítems al idioma destino devolviendo resultados en el orden original.
//
// Si falla un lote hacia llm-adapter, sus ítems vuelven con error por ítem (unavailable o internal_error)
// y el resto del pedido se responde igual. Solo devuelve error si ningún ítem quedó con texto y algún lote
// falló (el router lo traduce a 503/500), o si el cliente cancela el pedido.
func (s *Service) Translate(ctx context.Context, targetLang string, items []InputItem) ([]OutputItem, Stats, error) {
	if targetLang == "en" {
		out := make([]OutputItem, len(items))
		for i, item := range items {
			txt := item.Text
			out[i] = OutputItem{ID: item.ID, Text: &txt, Cached: false, Error: nil}
		}
		return out, Stats{}, nil
	}

	itemKeys := make([]string, len(items))
	uniqueKeys := make([]string, 0, len(items))
	type keySpec struct {
		text          string
		preserveTerms []string
	}
	specs := make(map[string]keySpec, len(items))

	for i, item := range items {
		normTerms := cache.NormalizePreserveTerms(item.PreserveTerms)
		key := cache.ComputeKey(targetLang, item.Text, normTerms)
		itemKeys[i] = key
		if _, exists := specs[key]; !exists {
			uniqueKeys = append(uniqueKeys, key)
			specs[key] = keySpec{text: strings.TrimSpace(item.Text), preserveTerms: normTerms}
		}
	}

	stats := Stats{
		Deduped: len(items) - len(uniqueKeys),
	}

	var hits map[string]string
	if s.store != nil && len(uniqueKeys) > 0 {
		var err error
		hits, err = s.store.GetMany(ctx, uniqueKeys)
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("falló lectura de caché SQLite; se continúa contra llm-adapter", "err", err.Error())
			}
			hits = nil
		}
	}

	resolved := make(map[string]resolvedKey, len(uniqueKeys))
	misses := make([]string, 0, len(uniqueKeys))
	var batchErr error
	for _, key := range uniqueKeys {
		if val, ok := hits[key]; ok {
			v := val
			resolved[key] = resolvedKey{text: &v, cached: true}
			stats.CacheHits++
		} else {
			misses = append(misses, key)
		}
	}
	stats.CacheMisses = len(misses)

	if len(misses) > 0 {
		var toFetch []fetchItem
		pending := make([]waitItem, 0, len(misses))

		s.mu.Lock()
		for _, key := range misses {
			if existing, ok := s.inflight[key]; ok {
				pending = append(pending, waitItem{key: key, entry: existing})
				continue
			}
			entry := &inflightEntry{done: make(chan struct{})}
			s.inflight[key] = entry
			spec := specs[key]
			pending = append(pending, waitItem{key: key, entry: entry})
			toFetch = append(toFetch, fetchItem{
				key:           key,
				text:          spec.text,
				preserveTerms: spec.preserveTerms,
				entry:         entry,
			})
		}
		s.mu.Unlock()

		if len(toFetch) > 0 {
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.fetchAndPersistBatches(targetLang, toFetch)
			}()
		}

		for _, w := range pending {
			select {
			case <-w.entry.done:
			case <-ctx.Done():
				return nil, stats, ctx.Err()
			}
			if w.entry.err != nil {
				if batchErr == nil {
					batchErr = w.entry.err
				}
				code := batchErrorCode(w.entry.err)
				resolved[w.key] = resolvedKey{errMsg: &code, failed: true}
				continue
			}
			resolved[w.key] = resolvedKey{
				text:   w.entry.text,
				cached: false,
				errMsg: w.entry.errMsg,
			}
		}
	}

	out := make([]OutputItem, len(items))
	withText := 0
	for i, item := range items {
		r := resolved[itemKeys[i]]
		var textPtr *string
		if r.text != nil {
			v := *r.text
			textPtr = &v
			withText++
		}
		var errPtr *string
		if r.errMsg != nil {
			e := *r.errMsg
			errPtr = &e
			if r.failed {
				stats.Failed++
			} else {
				stats.Invalid++
			}
		}
		out[i] = OutputItem{
			ID:     item.ID,
			Text:   textPtr,
			Cached: r.cached,
			Error:  errPtr,
		}
	}
	// Sin ningún texto resuelto no hay nada que mostrar: el lote fallido sigue siendo el error del pedido.
	if batchErr != nil && withText == 0 {
		return nil, stats, batchErr
	}
	return out, stats, nil
}

// batchErrorCode es el error por ítem de un lote fallido hacia llm-adapter.
func batchErrorCode(err error) string {
	if errors.Is(err, client.ErrUnavailable) {
		return ErrorUnavailable
	}
	return ErrorInternal
}

func (s *Service) fetchAndPersistBatches(targetLang string, toFetch []fetchItem) {
	resolvedCount := 0
	defer func() {
		// Garantiza limpieza ante un panic inesperado sin dejar goroutines bloqueadas.
		if resolvedCount < len(toFetch) {
			s.failInflight(toFetch[resolvedCount:], context.Canceled)
		}
	}()

	for lo := 0; lo < len(toFetch); lo += s.llmBatchSize {
		if err := s.serviceCtx.Err(); err != nil {
			s.failInflight(toFetch[lo:], fmt.Errorf("%w: %w", client.ErrUnavailable, err))
			resolvedCount = len(toFetch)
			return
		}
		hi := min(lo+s.llmBatchSize, len(toFetch))
		chunk := toFetch[lo:hi]

		reqItems := make([]client.TranslateItem, len(chunk))
		for i, f := range chunk {
			reqItems[i] = client.TranslateItem{
				ID:            f.key,
				Text:          f.text,
				PreserveTerms: f.preserveTerms,
			}
		}

		batchCtx, cancel := context.WithTimeout(s.serviceCtx, s.llmTimeout)
		resList, err := s.client.Translate(batchCtx, targetLang, reqItems)
		cancel()
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("falló un lote hacia llm-adapter; sus ítems y los pendientes vuelven con error",
					"target_lang", targetLang, "items", len(toFetch)-lo, "err", err.Error())
			}
			s.failInflight(toFetch[lo:], err)
			resolvedCount = len(toFetch)
			return
		}

		resByID := make(map[string]client.TranslateResult, len(resList))
		for _, r := range resList {
			resByID[r.ID] = r
		}

		toCache := make(map[string]string, len(chunk))
		for _, f := range chunk {
			r, ok := resByID[f.key]
			if ok && r.Error == nil && r.Text != nil && strings.TrimSpace(*r.Text) != "" {
				clean := strings.TrimSpace(*r.Text)
				f.entry.text = &clean
				toCache[f.key] = clean
			} else {
				errCode := ErrorInvalidOutput
				if ok && r.Error != nil && strings.TrimSpace(*r.Error) != "" {
					errCode = *r.Error
				}
				f.entry.errMsg = &errCode
			}
		}

		if s.store != nil && len(toCache) > 0 {
			storeCtx, storeCancel := context.WithTimeout(s.serviceCtx, 5*time.Second)
			if putErr := s.store.PutMany(storeCtx, targetLang, toCache); putErr != nil && s.logger != nil {
				s.logger.Warn("falló escritura en caché SQLite; se devuelve traducción sin cachear", "err", putErr.Error())
			}
			storeCancel()
		}

		s.mu.Lock()
		for _, f := range chunk {
			delete(s.inflight, f.key)
			close(f.entry.done)
		}
		s.mu.Unlock()
		resolvedCount = hi
	}
}

func (s *Service) failInflight(items []fetchItem, err error) {
	s.mu.Lock()
	for _, f := range items {
		f.entry.err = err
		delete(s.inflight, f.key)
		close(f.entry.done)
	}
	s.mu.Unlock()
}
