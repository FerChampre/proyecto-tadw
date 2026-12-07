package cache

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// PromptVersion se incluye en la clave de caché para invalidar automáticamente ante cambios de prompt.
const PromptVersion = "v1"

const maxSQLiteInChunk = 400

// Store define el contrato mínimo de caché persistente de traducciones.
type Store interface {
	GetMany(ctx context.Context, keys []string) (map[string]string, error)
	PutMany(ctx context.Context, targetLang string, entries map[string]string) error
	Close() error
}

// NormalizePreserveTerms recorta espacios, descarta vacíos, deduplica y ordena los términos.
func NormalizePreserveTerms(terms []string) []string {
	if len(terms) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(terms))
	out := make([]string, 0, len(terms))
	for _, raw := range terms {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	slices.Sort(out)
	return out
}

// ComputeKey calcula el hash SHA-256 determinista del contenido, idioma y términos protegidos.
func ComputeKey(targetLang, text string, preserveTerms []string) string {
	cleanText := strings.TrimSpace(text)
	normTerms := NormalizePreserveTerms(preserveTerms)
	payload := PromptVersion + "|" + targetLang + "|" + cleanText + "|" + strings.Join(normTerms, "\x1f")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// SQLiteStore implementa Store sobre SQLite en modo WAL con poda LRU.
type SQLiteStore struct {
	mu         sync.Mutex
	db         *sql.DB
	maxEntries int
	logger     *slog.Logger
	nowFn      func() time.Time
}

// OpenSQLite abre o crea la base SQLite configurando WAL y creando el esquema necesario.
func OpenSQLite(dbPath string, maxEntries int, logger *slog.Logger) (*SQLiteStore, error) {
	if maxEntries < 1 {
		return nil, fmt.Errorf("maxEntries debe ser >= 1 (got %d)", maxEntries)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("crear directorio de caché: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("abrir sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, stmt := range pragmas {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("configurar pragma %q: %w", stmt, err)
		}
	}

	schema := `
CREATE TABLE IF NOT EXISTS translations (
	cache_key        TEXT PRIMARY KEY,
	target_lang      TEXT NOT NULL,
	translated_text  TEXT NOT NULL,
	created_at       INTEGER NOT NULL,
	last_accessed_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_translations_lru
	ON translations (last_accessed_at ASC);`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("crear esquema de caché: %w", err)
	}

	return &SQLiteStore{
		db:         db,
		maxEntries: maxEntries,
		logger:     logger,
		nowFn:      time.Now,
	}, nil
}

// Close cierra la conexión subyacente a SQLite.
func (s *SQLiteStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// GetMany busca claves en bloque y actualiza last_accessed_at en las encontradas.
func (s *SQLiteStore) GetMany(ctx context.Context, keys []string) (map[string]string, error) {
	result := make(map[string]string, len(keys))
	if len(keys) == 0 {
		return result, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	nowNano := s.nowFn().UTC().UnixNano()
	var hitKeys []string

	for lo := 0; lo < len(keys); lo += maxSQLiteInChunk {
		hi := min(lo+maxSQLiteInChunk, len(keys))
		chunk := keys[lo:hi]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, k := range chunk {
			args[i] = k
		}

		query := fmt.Sprintf("SELECT cache_key, translated_text FROM translations WHERE cache_key IN (%s)", placeholders)
		rows, err := s.db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[k] = v
			hitKeys = append(hitKeys, k)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}

	if len(hitKeys) > 0 {
		if err := s.touchAccessed(ctx, hitKeys, nowNano); err != nil && s.logger != nil {
			s.logger.Warn("no se pudo actualizar last_accessed_at en caché", "err", err.Error())
		}
	}
	return result, nil
}

func (s *SQLiteStore) touchAccessed(ctx context.Context, keys []string, nowNano int64) error {
	for lo := 0; lo < len(keys); lo += maxSQLiteInChunk {
		hi := min(lo+maxSQLiteInChunk, len(keys))
		chunk := keys[lo:hi]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, 0, len(chunk)+1)
		args = append(args, nowNano)
		for _, k := range chunk {
			args = append(args, k)
		}
		stmt := fmt.Sprintf("UPDATE translations SET last_accessed_at = ? WHERE cache_key IN (%s)", placeholders)
		if _, err := s.db.ExecContext(ctx, stmt, args...); err != nil {
			return err
		}
	}
	return nil
}

// PutMany inserta o actualiza traducciones válidas y aplica poda LRU si excede maxEntries.
func (s *SQLiteStore) PutMany(ctx context.Context, targetLang string, entries map[string]string) error {
	if len(entries) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO translations (cache_key, target_lang, translated_text, created_at, last_accessed_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(cache_key) DO UPDATE SET
			translated_text = excluded.translated_text,
			last_accessed_at = excluded.last_accessed_at
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	nowNano := s.nowFn().UTC().UnixNano()
	for k, v := range entries {
		if _, err := stmt.ExecContext(ctx, k, targetLang, v, nowNano, nowNano); err != nil {
			return err
		}
	}

	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM translations").Scan(&count); err != nil {
		return err
	}
	if excess := count - s.maxEntries; excess > 0 {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM translations
			WHERE cache_key IN (
				SELECT cache_key FROM translations
				ORDER BY last_accessed_at ASC, cache_key ASC
				LIMIT ?
			)
		`, excess); err != nil {
			return err
		}
	}

	return tx.Commit()
}
