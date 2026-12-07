package translation

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"dcic-flix26/translator/internal/cache"
	"dcic-flix26/translator/internal/client"
)

const ErrorInvalidOutput = "invalid_output"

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
	Invalid     int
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

// Translate traduce los ítems al idioma destino devolviendo resultados en el orden original.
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
		var toWait []waitItem

		s.mu.Lock()
		for _, key := range misses {
			if existing, ok := s.inflight[key]; ok {
				toWait = append(toWait, waitItem{key: key, entry: existing})
				continue
			}
			entry := &inflightEntry{done: make(chan struct{})}
			s.inflight[key] = entry
			spec := specs[key]
			toFetch = append(toFetch, fetchItem{
				key:           key,
				text:          spec.text,
				preserveTerms: spec.preserveTerms,
				entry:         entry,
			})
		}
		s.mu.Unlock()

		if len(toFetch) > 0 {
			if err := s.fetchAndPersistBatches(targetLang, toFetch); err != nil {
				return nil, stats, err
			}
			for _, f := range toFetch {
				resolved[f.key] = resolvedKey{
					text:   f.entry.text,
					cached: false,
					errMsg: f.entry.errMsg,
				}
			}
		}

		for _, w := range toWait {
			select {
			case <-w.entry.done:
			case <-ctx.Done():
				return nil, stats, ctx.Err()
			}
			if w.entry.err != nil {
				return nil, stats, w.entry.err
			}
			resolved[w.key] = resolvedKey{
				text:   w.entry.text,
				cached: false,
				errMsg: w.entry.errMsg,
			}
		}
	}

	out := make([]OutputItem, len(items))
	for i, item := range items {
		r := resolved[itemKeys[i]]
		var textPtr *string
		if r.text != nil {
			v := *r.text
			textPtr = &v
		}
		var errPtr *string
		if r.errMsg != nil {
			e := *r.errMsg
			errPtr = &e
			stats.Invalid++
		}
		out[i] = OutputItem{
			ID:     item.ID,
			Text:   textPtr,
			Cached: r.cached,
			Error:  errPtr,
		}
	}
	return out, stats, nil
}

func (s *Service) fetchAndPersistBatches(targetLang string, toFetch []fetchItem) error {
	resolvedCount := 0
	defer func() {
		// Garantiza limpieza ante un panic inesperado sin dejar goroutines bloqueadas.
		if resolvedCount < len(toFetch) {
			s.failInflight(toFetch[resolvedCount:], context.Canceled)
		}
	}()

	for lo := 0; lo < len(toFetch); lo += s.llmBatchSize {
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
			s.failInflight(toFetch[lo:], err)
			resolvedCount = len(toFetch)
			return err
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
	return nil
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
