// Package remotegate controla la cuota diaria, separación por RPM y pausas tras errores
// de proveedores LLM remotos, de forma segura para uso concurrente entre servicios.
package remotegate

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"dcic-flix26/llm-adapter/internal/provider"
)

// Pausas del remoto después de un error. Mientras dura una, los pedidos van directo al
// modelo local, sin pagar el timeout remoto en cada uno.
const (
	pauseUnavailable = 60 * time.Second // ErrUnavailable, ErrUnreadable y 429 sin retryDelay
	pauseConfig      = 10 * time.Minute // ErrConfig: key inválida, modelo inexistente
	maxRPMWait       = 10 * time.Second // más espera que esto: el pedido va al modelo local
)

// quotaZone es la zona en la que Google reinicia las cuotas diarias.
const quotaZone = "America/Los_Angeles"

// Gate decide si un pedido puede ir al modelo remoto: lleva la cuota diaria, la
// separación entre llamadas (pedidos por minuto) y las pausas tras un error. Es seguro
// para uso concurrente.
type Gate struct {
	dailyLimit  int
	minInterval time.Duration // separación mínima entre dos llamadas: 60 s / RPM
	maxWait     time.Duration
	logger      *slog.Logger

	// Inyectables para los tests.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	loc   *time.Location

	mu          sync.Mutex
	day         time.Time // inicio (medianoche del Pacífico) del día de cuota en curso
	used        int       // intentos del día
	nextSlot    time.Time // primer instante en que puede arrancar la próxima llamada
	pausedUntil time.Time
	pauseReason string
	paused      bool // hay una pausa de la que todavía no se logueó la salida
	limitLogged bool // ya se logueó que se agotó el límite diario de este día
}

// New crea un Gate compartible entre servicios que usen la misma clave remota.
func New(dailyLimit, rpm int, logger *slog.Logger) *Gate {
	if logger == nil {
		logger = slog.Default()
	}
	if rpm <= 0 {
		rpm = 1
	}
	loc, err := time.LoadLocation(quotaZone)
	if err != nil {
		// main.go importa time/tzdata, así que no debería pasar. Sin la zona, el día
		// de cuota se parte en UTC.
		logger.Error("no se pudo cargar la zona horaria de la cuota; se usa UTC", "zone", quotaZone, "err", err.Error())
		loc = time.UTC
	}
	return &Gate{
		dailyLimit:  dailyLimit,
		minInterval: time.Minute / time.Duration(rpm),
		maxWait:     maxRPMWait,
		logger:      logger,
		now:         time.Now,
		sleep:       sleepCtx,
		loc:         loc,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Used devuelve la cantidad de intentos consumidos en el día de cuota actual.
func (g *Gate) Used() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.used
}

// Acquire reserva un lugar para una llamada remota. Devuelve false si el pedido tiene
// que ir al modelo local (pausa, cuota diaria agotada o espera por RPM demasiado larga),
// o el error del contexto si se canceló mientras esperaba su turno.
func (g *Gate) Acquire(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	g.mu.Lock()
	now := g.now()
	g.rollDay(now)

	if g.paused && !now.Before(g.pausedUntil) {
		g.paused = false
		g.logger.Info("el modelo remoto vuelve a usarse", "paused_for", g.pauseReason)
	}
	if now.Before(g.pausedUntil) {
		g.mu.Unlock()
		return false, nil
	}
	if g.used >= g.dailyLimit {
		if !g.limitLogged {
			g.limitLogged = true
			g.logger.Warn("se agotó el límite diario del modelo remoto: los pedidos van al modelo local hasta el reinicio",
				"daily_limit", g.dailyLimit, "reset_at", g.nextReset(now).Format(time.RFC3339))
		}
		g.mu.Unlock()
		return false, nil
	}
	start := now
	if g.nextSlot.After(start) {
		start = g.nextSlot
	}
	wait := start.Sub(now)
	if wait > g.maxWait {
		g.mu.Unlock()
		return false, nil
	}
	g.used++
	g.nextSlot = start.Add(g.minInterval)
	g.mu.Unlock()

	if err := g.sleep(ctx, wait); err != nil {
		return false, err
	}
	return true, nil
}

// Failure registra el error de una llamada remota y pausa el remoto según su tipo.
func (g *Gate) Failure(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.rollDay(now)

	var quota *provider.QuotaError
	var pause time.Duration
	reason := "no disponible"
	level := slog.LevelWarn
	switch {
	case errors.As(err, &quota) && quota.Daily:
		pause = g.nextReset(now).Sub(now)
		reason = "cuota diaria agotada"
	case errors.As(err, &quota):
		pause = quota.RetryAfter
		if pause <= 0 {
			pause = pauseUnavailable
		}
		reason = "cuota por minuto agotada"
	case errors.Is(err, provider.ErrConfig):
		pause = pauseConfig
		reason = "rechazo por configuración"
		level = slog.LevelError
	case errors.Is(err, provider.ErrUnreadable):
		pause = pauseUnavailable
		reason = "respuesta ilegible"
	default:
		pause = pauseUnavailable
	}

	until := now.Add(pause)
	if !until.After(g.pausedUntil) {
		return // ya hay una pausa igual o más larga
	}
	wasPaused := now.Before(g.pausedUntil)
	g.pausedUntil = until
	g.pauseReason = reason
	g.paused = true
	if !wasPaused {
		g.logger.Log(context.Background(), level, "el modelo remoto se pausa: los pedidos van al modelo local",
			"reason", reason, "pause_s", int(pause.Seconds()), "err", err.Error())
	}
}

// rollDay reinicia el contador diario si empezó un nuevo día de cuota. g.mu tomado.
func (g *Gate) rollDay(now time.Time) {
	day := g.dayStart(now)
	if !day.Equal(g.day) {
		g.day = day
		g.used = 0
		g.limitLogged = false
	}
}

func (g *Gate) dayStart(now time.Time) time.Time {
	local := now.In(g.loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, g.loc)
}

// nextReset es la próxima medianoche del Pacífico.
func (g *Gate) nextReset(now time.Time) time.Time {
	local := now.In(g.loc)
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, g.loc)
}
