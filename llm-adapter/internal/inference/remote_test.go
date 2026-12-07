package inference

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"dcic-flix26/llm-adapter/internal/provider"
)

// fakeClock es un reloj manual: sleep avanza la hora en vez de esperar.
type fakeClock struct {
	mu   sync.Mutex
	t    time.Time
	last time.Duration
	hold bool // sleep no avanza la hora: simula pedidos concurrentes que esperan a la vez
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.last = d
	if !c.hold {
		c.t = c.t.Add(d)
	}
	c.mu.Unlock()
	return nil
}

func pacific(t *testing.T, value string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", value, loc)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func newTestGate(t *testing.T, start time.Time, dailyLimit, rpm int) (*remoteGate, *fakeClock, *bytes.Buffer) {
	t.Helper()
	clock := &fakeClock{t: start}
	logs := &bytes.Buffer{}
	gate := newRemoteGate(dailyLimit, rpm, slog.New(slog.NewTextHandler(logs, nil)))
	gate.now = clock.now
	gate.sleep = clock.sleep
	return gate, clock, logs
}

func mustAcquire(t *testing.T, gate *remoteGate, want bool) {
	t.Helper()
	got, err := gate.acquire(context.Background())
	if err != nil || got != want {
		t.Fatalf("acquire = %v, %v; want %v", got, err, want)
	}
}

func TestGateLimiteDiarioYReinicioAMedianocheDelPacifico(t *testing.T) {
	gate, clock, logs := newTestGate(t, pacific(t, "2026-12-06 23:59:00"), 3, 6000)
	for range 3 {
		mustAcquire(t, gate, true)
	}
	mustAcquire(t, gate, false) // agotado: va al modelo local
	mustAcquire(t, gate, false)
	if n := strings.Count(logs.String(), "límite diario"); n != 1 {
		t.Fatalf("se logueó %d veces el límite diario, want 1", n)
	}

	// 00:00:30 del Pacífico: día nuevo, contador en cero.
	clock.t = pacific(t, "2026-12-07 00:00:30")
	for range 3 {
		mustAcquire(t, gate, true)
	}
	mustAcquire(t, gate, false)
}

func TestGateElDiaNoSeReiniciaEnUTC(t *testing.T) {
	// 2026-12-07 00:30 UTC son las 16:30 del 6 en el Pacífico: sigue siendo el mismo día.
	gate, clock, _ := newTestGate(t, pacific(t, "2026-12-06 15:00:00"), 1, 6000)
	mustAcquire(t, gate, true)
	clock.t = time.Date(2026, 12, 7, 0, 30, 0, 0, time.UTC)
	mustAcquire(t, gate, false)
}

func TestGateSeparacionPorRPM(t *testing.T) {
	gate, clock, _ := newTestGate(t, pacific(t, "2026-12-06 10:00:00"), 500, 15) // 4 s entre llamadas
	clock.hold = true
	for i, wantWait := range []time.Duration{0, 4 * time.Second, 8 * time.Second} {
		mustAcquire(t, gate, true)
		if clock.last != wantWait {
			t.Fatalf("llamada %d: esperó %s, want %s", i, clock.last, wantWait)
		}
	}
	// La cuarta tendría que esperar 12 s (> 10 s): va al modelo local y no gasta el contador.
	before := gate.used
	mustAcquire(t, gate, false)
	if gate.used != before {
		t.Fatal("un pedido rechazado por la espera no reserva lugar")
	}
	// Un rato después la fila se despejó.
	clock.advance(20 * time.Second)
	mustAcquire(t, gate, true)
	if clock.last != 0 {
		t.Fatalf("esperó %s con la fila vacía", clock.last)
	}

	// Sin concurrencia (el reloj avanza al esperar), los pedidos de a uno esperan 4 s cada vez.
	clock.hold = false
	mustAcquire(t, gate, true)
	if clock.last != 4*time.Second {
		t.Fatalf("esperó %s, want 4s", clock.last)
	}
}

func TestGateEsperaRespetaElContexto(t *testing.T) {
	gate, _, _ := newTestGate(t, pacific(t, "2026-12-06 10:00:00"), 500, 15)
	mustAcquire(t, gate, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ok, err := gate.acquire(ctx); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire = %v, %v", ok, err)
	}
}

func TestGatePausas(t *testing.T) {
	quotaMinute := &provider.QuotaError{RetryAfter: 25 * time.Second}
	quotaMinuteNoDelay := &provider.QuotaError{}
	quotaDaily := &provider.QuotaError{Daily: true, RetryAfter: 5 * time.Second}
	for _, tc := range []struct {
		name  string
		err   error
		pause time.Duration
	}{
		{"no disponible", fmt.Errorf("%w: 503", provider.ErrUnavailable), 60 * time.Second},
		{"ilegible", fmt.Errorf("%w: MAX_TOKENS", provider.ErrUnreadable), 60 * time.Second},
		{"429 por minuto con retryDelay", quotaMinute, 25 * time.Second},
		{"429 por minuto sin retryDelay", quotaMinuteNoDelay, 60 * time.Second},
		{"configuración", fmt.Errorf("%w: 403", provider.ErrConfig), 10 * time.Minute},
		{"429 diario", quotaDaily, 2 * time.Hour}, // de las 22:00 a la medianoche del Pacífico
	} {
		gate, clock, logs := newTestGate(t, pacific(t, "2026-12-06 22:00:00"), 500, 6000)
		mustAcquire(t, gate, true)
		gate.failure(tc.err)
		gate.failure(tc.err) // un segundo error en la misma pausa no la reinicia ni se loguea otra vez
		mustAcquire(t, gate, false)
		clock.advance(tc.pause - time.Second)
		mustAcquire(t, gate, false)
		clock.advance(2 * time.Second)
		mustAcquire(t, gate, true)
		mustAcquire(t, gate, true)
		if n := strings.Count(logs.String(), "se pausa"); n != 1 {
			t.Fatalf("%s: la entrada a la pausa se logueó %d veces", tc.name, n)
		}
		if n := strings.Count(logs.String(), "vuelve a usarse"); n != 1 {
			t.Fatalf("%s: la salida de la pausa se logueó %d veces", tc.name, n)
		}
	}
}

func TestGatePausaPorConfigLogueaComoError(t *testing.T) {
	gate, _, logs := newTestGate(t, pacific(t, "2026-12-06 10:00:00"), 500, 6000)
	gate.failure(fmt.Errorf("%w: 403", provider.ErrConfig))
	if !strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("log: %s", logs.String())
	}
}

func TestGatePausaDiariaDuraHastaLaMedianocheYReiniciaElContador(t *testing.T) {
	gate, clock, _ := newTestGate(t, pacific(t, "2026-12-06 22:00:00"), 500, 6000)
	mustAcquire(t, gate, true)
	gate.failure(&provider.QuotaError{Daily: true})
	clock.advance(119 * time.Minute)
	mustAcquire(t, gate, false)
	clock.advance(2 * time.Minute) // 00:01 del día siguiente
	mustAcquire(t, gate, true)
}
