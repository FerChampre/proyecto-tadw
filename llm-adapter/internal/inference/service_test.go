package inference

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dcic-flix26/llm-adapter/internal/provider"
)

// scripted es un proveedor de test: cuenta las llamadas en curso y responde con
// respond, o con una nota válida por ítem si respond es nil.
type scripted struct {
	delay   time.Duration
	respond func(ctx context.Context, items []provider.Item) ([]provider.Output, error)

	mu          sync.Mutex
	inFlight    int
	maxInFlight int
	calls       atomic.Int32
}

func (s *scripted) Infer(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
	s.calls.Add(1)
	s.mu.Lock()
	s.inFlight++
	s.maxInFlight = max(s.maxInFlight, s.inFlight)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inFlight--
		s.mu.Unlock()
	}()

	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.respond != nil {
		return s.respond(ctx, items)
	}
	return validOutputs(items), nil
}

// validOutputs da a cada ítem "rN" la nota N%5+1.
func validOutputs(items []provider.Item) []provider.Output {
	outs := make([]provider.Output, len(items))
	for i, item := range items {
		n, _ := strconv.Atoi(item.ID[1:])
		outs[i] = provider.Output{
			Rating:        []byte(strconv.Itoa(n%5 + 1)),
			Justification: []byte(`"Justificación de ` + item.ID + `"`),
		}
	}
	return outs
}

func makeItems(n int) []provider.Item {
	items := make([]provider.Item, n)
	for i := range items {
		items[i] = provider.Item{ID: fmt.Sprintf("r%d", i), Text: "texto"}
	}
	return items
}

func newService(p provider.Provider, itemsPerCall, maxConcurrency int, timeout time.Duration) *Service {
	return New(p, itemsPerCall, maxConcurrency, timeout, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func assertValidInOrder(t *testing.T, results []Result, n int) {
	t.Helper()
	if len(results) != n {
		t.Fatalf("got %d resultados, want %d", len(results), n)
	}
	for i, result := range results {
		if result.ID != fmt.Sprintf("r%d", i) {
			t.Fatalf("posición %d: id %s", i, result.ID)
		}
		if result.Error != nil || *result.Rating != i%5+1 {
			t.Fatalf("posición %d: %+v", i, result)
		}
	}
}

func TestI1_ResultadosValidosEnOrden(t *testing.T) {
	service := newService(&scripted{}, 5, 2, time.Second)
	results, stats, err := service.Infer(context.Background(), makeItems(3))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 3)
	if stats.Calls != 1 || stats.Invalid != 0 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestA9_ElPedidoSeRepartePorItemsPorLlamada(t *testing.T) {
	p := &scripted{delay: 5 * time.Millisecond}
	results, stats, err := newService(p, 5, 2, time.Second).Infer(context.Background(), makeItems(17))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 17)
	if stats.Calls != 4 || p.calls.Load() != 4 {
		t.Fatalf("llamadas: stats %d, proveedor %d; want 4", stats.Calls, p.calls.Load())
	}
}

func TestI2_UnaNotaInvalidaNoAfectaALasDemas(t *testing.T) {
	p := &scripted{respond: func(_ context.Context, items []provider.Item) ([]provider.Output, error) {
		outs := validOutputs(items)
		outs[1].Rating = []byte("7")
		return outs, nil
	}}
	results, stats, err := newService(p, 5, 2, time.Second).Infer(context.Background(), makeItems(3))
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Error != nil || results[1].Error == nil || results[2].Error != nil || stats.Invalid != 1 {
		t.Fatalf("got %+v", results)
	}
}

func TestI15_UnaLlamadaIlegibleSoloInvalidaSusItems(t *testing.T) {
	p := &scripted{respond: func(_ context.Context, items []provider.Item) ([]provider.Output, error) {
		if items[0].ID == "r10" { // la tercera llamada: r10..r14
			return nil, fmt.Errorf("%w: no es JSON", provider.ErrUnreadable)
		}
		return validOutputs(items), nil
	}}
	results, stats, err := newService(p, 5, 2, time.Second).Infer(context.Background(), makeItems(20))
	if err != nil {
		t.Fatal(err)
	}
	for i, result := range results {
		broken := i >= 10 && i < 15
		if (result.Error != nil) != broken || result.ID != fmt.Sprintf("r%d", i) {
			t.Fatalf("posición %d: %+v", i, result)
		}
	}
	if stats.Invalid != 5 || stats.Unreadable != 1 || stats.Calls != 4 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestI16_LimiteGlobalEntrePedidosConcurrentes(t *testing.T) {
	p := &scripted{delay: 20 * time.Millisecond}
	service := newService(p, 5, 2, time.Second)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results, _, err := service.Infer(context.Background(), makeItems(20))
			if err == nil && len(results) != 20 {
				err = errors.New("faltan resultados")
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if p.maxInFlight != 2 {
		t.Fatalf("máximo de llamadas en curso = %d, want 2", p.maxInFlight)
	}
	if p.calls.Load() != 8 {
		t.Fatalf("llamadas = %d, want 8", p.calls.Load())
	}
}

func TestI17_UnaLlamadaQuePasaElTimeoutHaceFallarElPedido(t *testing.T) {
	p := &scripted{respond: func(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
		if items[0].ID == "r5" {
			<-ctx.Done() // nunca responde
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("%w: timeout", provider.ErrUnavailable)
			}
			return nil, ctx.Err()
		}
		return validOutputs(items), nil
	}}
	start := time.Now()
	_, _, err := newService(p, 5, 2, 50*time.Millisecond).Infer(context.Background(), makeItems(20))
	if !errors.Is(err, provider.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("tardó %s: los demás grupos no se cancelaron", elapsed)
	}
}

func TestPrimerErrorDeDisponibilidadCancelaLosDemas(t *testing.T) {
	var canceled atomic.Int32
	p := &scripted{respond: func(ctx context.Context, items []provider.Item) ([]provider.Output, error) {
		if items[0].ID == "r0" {
			return nil, fmt.Errorf("%w: conexión rechazada", provider.ErrUnavailable)
		}
		<-ctx.Done()
		canceled.Add(1)
		return nil, ctx.Err()
	}}
	_, _, err := newService(p, 5, 4, time.Minute).Infer(context.Background(), makeItems(20))
	if !errors.Is(err, provider.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if canceled.Load() == 0 {
		t.Fatal("ningún grupo vio la cancelación")
	}
}

func TestErrorDeConfiguracion(t *testing.T) {
	p := &scripted{respond: func(context.Context, []provider.Item) ([]provider.Output, error) {
		return nil, fmt.Errorf("%w: status 404", provider.ErrConfig)
	}}
	_, _, err := newService(p, 5, 2, time.Second).Infer(context.Background(), makeItems(3))
	if !errors.Is(err, provider.ErrConfig) {
		t.Fatalf("err = %v", err)
	}
}

func TestClienteQueCortaLiberaLosLugares(t *testing.T) {
	p := &scripted{delay: time.Hour}
	service := newService(p, 5, 2, time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := service.Infer(ctx, makeItems(20)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	// Los lugares del semáforo quedaron libres: un pedido nuevo se resuelve.
	p.delay = 0
	if _, _, err := service.Infer(context.Background(), makeItems(20)); err != nil {
		t.Fatal(err)
	}
}

func TestFakeCumpleLaValidacion(t *testing.T) {
	results, stats, err := newService(provider.Fake{}, 5, 2, time.Second).Infer(context.Background(), makeItems(12))
	if err != nil || stats.Invalid != 0 {
		t.Fatalf("err %v, stats %+v", err, stats)
	}
	for _, result := range results {
		if *result.Rating != provider.FakeRating(result.ID) || *result.Justification != provider.FakeJustification {
			t.Fatalf("got %+v", result)
		}
	}
}

func TestSplit(t *testing.T) {
	for _, tc := range []struct{ n, size, groups, last int }{
		{1, 5, 1, 1}, {5, 5, 1, 5}, {6, 5, 2, 1}, {20, 5, 4, 5}, {20, 1, 20, 1}, {3, 10, 1, 3},
	} {
		spans := split(tc.n, tc.size)
		if len(spans) != tc.groups || spans[len(spans)-1].hi-spans[len(spans)-1].lo != tc.last ||
			spans[len(spans)-1].hi != tc.n {
			t.Fatalf("split(%d, %d) = %v", tc.n, tc.size, spans)
		}
	}
}

// --- Modelo remoto -----------------------------------------------------------

// newRemoteService arma un servicio con un local y un remoto de test. El RPM es tan
// alto que la espera entre llamadas es de un milisegundo.
func newRemoteService(local, remote provider.Provider, dailyLimit int) *Service {
	service := newService(local, 5, 4, time.Second)
	service.EnableRemote(remote, time.Second, dailyLimit, 60000)
	return service
}

func TestRemotoOK_UnaSolaLlamadaYNingunaLocal(t *testing.T) {
	local, remote := &scripted{}, &scripted{}
	results, stats, err := newRemoteService(local, remote, 500).Infer(context.Background(), makeItems(20))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 20)
	if remote.calls.Load() != 1 || local.calls.Load() != 0 {
		t.Fatalf("llamadas: remoto %d, local %d", remote.calls.Load(), local.calls.Load())
	}
	if stats.RemoteCalls != 1 || stats.LocalItems != 0 || stats.Calls != 0 || stats.Invalid != 0 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestRemotoConError_RespaldoLocalDivididoYPausa(t *testing.T) {
	for name, remoteErr := range map[string]error{
		"no disponible": provider.ErrUnavailable,
		"ilegible":      provider.ErrUnreadable,
		"configuración": provider.ErrConfig,
		"cuota":         &provider.QuotaError{},
	} {
		local := &scripted{}
		remote := &scripted{respond: func(context.Context, []provider.Item) ([]provider.Output, error) {
			return nil, fmt.Errorf("%w: falla de test", remoteErr)
		}}
		service := newRemoteService(local, remote, 500)
		results, stats, err := service.Infer(context.Background(), makeItems(20))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		assertValidInOrder(t, results, 20)
		if local.calls.Load() != 4 || stats.Calls != 4 || stats.LocalItems != 20 || stats.RemoteCalls != 1 {
			t.Fatalf("%s: local %d, stats %+v", name, local.calls.Load(), stats)
		}

		// El remoto quedó en pausa: el pedido siguiente va directo al local.
		results, stats, err = service.Infer(context.Background(), makeItems(20))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		assertValidInOrder(t, results, 20)
		if remote.calls.Load() != 1 || stats.RemoteCalls != 0 || stats.LocalItems != 20 {
			t.Fatalf("%s: remoto %d, stats %+v", name, remote.calls.Load(), stats)
		}
	}
}

func TestRemotoConItemsInvalidos_SoloEsosVanAlLocal(t *testing.T) {
	var localIDs []string
	local := &scripted{respond: func(_ context.Context, items []provider.Item) ([]provider.Output, error) {
		for _, item := range items {
			localIDs = append(localIDs, item.ID)
		}
		return validOutputs(items), nil
	}}
	remote := &scripted{respond: func(_ context.Context, items []provider.Item) ([]provider.Output, error) {
		outs := validOutputs(items)
		outs[2].Rating = []byte("7")
		outs[7].Justification = nil
		return outs, nil
	}}
	results, stats, err := newRemoteService(local, remote, 500).Infer(context.Background(), makeItems(10))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 10)
	if fmt.Sprint(localIDs) != "[r2 r7]" {
		t.Fatalf("al local fueron %v", localIDs)
	}
	if stats.RemoteCalls != 1 || stats.LocalItems != 2 || stats.Calls != 1 || stats.Invalid != 0 {
		t.Fatalf("stats %+v", stats)
	}
}

// remoteWithTwoInvalid es un remoto que resuelve r0, r2 y r4, y deja r1 (nota fuera de
// rango) y r3 (sin justificación) inválidos.
func remoteWithTwoInvalid() *scripted {
	return &scripted{respond: func(_ context.Context, items []provider.Item) ([]provider.Output, error) {
		outs := validOutputs(items)
		outs[1].Rating = []byte("0")
		outs[3].Justification = nil
		return outs, nil
	}}
}

// G6: si el modelo local no puede atender los ítems que el remoto dejó inválidos, no
// queda modelo para ellos. Es falta de disponibilidad: el pedido entero falla, sin
// resultados parciales, y no vuelve como invalid_output (que el sanitizer eliminaría).
func TestRemotoConItemsInvalidos_SinModeloLocalFallaElPedido(t *testing.T) {
	for name, tc := range map[string]struct {
		respond func(context.Context, []provider.Item) ([]provider.Output, error)
		want    error
	}{
		"ollama caído": {
			respond: func(context.Context, []provider.Item) ([]provider.Output, error) {
				return nil, fmt.Errorf("%w: conexión rechazada", provider.ErrUnavailable)
			},
			want: provider.ErrUnavailable,
		},
		"timeout local": {
			respond: func(ctx context.Context, _ []provider.Item) ([]provider.Output, error) {
				<-ctx.Done() // no responde dentro de LLM_TIMEOUT_S
				return nil, fmt.Errorf("%w: timeout", provider.ErrUnavailable)
			},
			want: provider.ErrUnavailable,
		},
		"configuración": {
			respond: func(context.Context, []provider.Item) ([]provider.Output, error) {
				return nil, fmt.Errorf("%w: status 404", provider.ErrConfig)
			},
			want: provider.ErrConfig,
		},
	} {
		local, remote := &scripted{respond: tc.respond}, remoteWithTwoInvalid()
		service := newRemoteService(local, remote, 500)
		service.timeout = 20 * time.Millisecond
		results, stats, err := service.Infer(context.Background(), makeItems(5))
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", name, err, tc.want)
		}
		if results != nil {
			t.Fatalf("%s: con error no hay resultados parciales: %+v", name, results)
		}
		if remote.calls.Load() != 1 || local.calls.Load() != 1 {
			t.Fatalf("%s: llamadas: remoto %d, local %d", name, remote.calls.Load(), local.calls.Load())
		}
		if stats.RemoteCalls != 1 || stats.LocalItems != 2 || stats.Calls != 1 {
			t.Fatalf("%s: stats %+v", name, stats)
		}
	}
}

// G12: si el modelo local responde pero tampoco resuelve los ítems inválidos del remoto,
// esos ítems vuelven con invalid_output y el pedido sale bien, con los demás válidos.
func TestRemotoConItemsInvalidos_SiElLocalTampocoLosResuelveSonInvalidOutput(t *testing.T) {
	for name, tc := range map[string]struct {
		respond    func(context.Context, []provider.Item) ([]provider.Output, error)
		unreadable int
	}{
		"respuesta ilegible": {
			respond: func(context.Context, []provider.Item) ([]provider.Output, error) {
				return nil, fmt.Errorf("%w: no es JSON", provider.ErrUnreadable)
			},
			unreadable: 1,
		},
		"nota fuera de rango": {
			respond: func(_ context.Context, items []provider.Item) ([]provider.Output, error) {
				outs := validOutputs(items)
				for i := range outs {
					outs[i].Rating = []byte("7")
				}
				return outs, nil
			},
		},
	} {
		local, remote := &scripted{respond: tc.respond}, remoteWithTwoInvalid()
		results, stats, err := newRemoteService(local, remote, 500).Infer(context.Background(), makeItems(5))
		if err != nil {
			t.Fatalf("%s: el modelo respondió, no es falta de disponibilidad: %v", name, err)
		}
		if len(results) != 5 {
			t.Fatalf("%s: %d resultados", name, len(results))
		}
		for i, result := range results {
			broken := i == 1 || i == 3
			if result.ID != fmt.Sprintf("r%d", i) || (result.Error != nil) != broken {
				t.Fatalf("%s: posición %d: %+v", name, i, result)
			}
			if broken && (*result.Error != ErrorInvalidOutput || result.Rating != nil || result.Justification != nil) {
				t.Fatalf("%s: posición %d: %+v", name, i, result)
			}
		}
		if stats.RemoteCalls != 1 || stats.LocalItems != 2 || stats.Calls != 1 ||
			stats.Invalid != 2 || stats.Unreadable != tc.unreadable {
			t.Fatalf("%s: stats %+v", name, stats)
		}
	}
}

// Si el cliente corta mientras el local reintenta los inválidos del remoto, se devuelve
// el error del contexto, no ErrUnavailable.
func TestRemotoConItemsInvalidos_ClienteQueCortaDuranteElRespaldo(t *testing.T) {
	local := &scripted{delay: time.Hour}
	service := newRemoteService(local, remoteWithTwoInvalid(), 500)
	service.timeout = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := service.Infer(ctx, makeItems(5)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestRemotoConCuotaAgotada_VaDirectoAlLocal(t *testing.T) {
	local, remote := &scripted{}, &scripted{}
	service := newRemoteService(local, remote, 2)
	for range 2 {
		if _, _, err := service.Infer(context.Background(), makeItems(5)); err != nil {
			t.Fatal(err)
		}
	}
	if remote.calls.Load() != 2 || local.calls.Load() != 0 {
		t.Fatalf("llamadas: remoto %d, local %d", remote.calls.Load(), local.calls.Load())
	}
	results, stats, err := service.Infer(context.Background(), makeItems(5))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 5)
	if remote.calls.Load() != 2 || local.calls.Load() != 1 || stats.RemoteCalls != 0 || stats.LocalItems != 5 {
		t.Fatalf("remoto %d, local %d, stats %+v", remote.calls.Load(), local.calls.Load(), stats)
	}
}

func TestRemotoConClienteQueCorta_SinRespaldo(t *testing.T) {
	local := &scripted{}
	remote := &scripted{respond: func(ctx context.Context, _ []provider.Item) ([]provider.Output, error) {
		<-ctx.Done()
		return nil, fmt.Errorf("%w: %v", provider.ErrUnavailable, ctx.Err())
	}}
	service := newRemoteService(local, remote, 500)
	service.remoteTimeout = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := service.Infer(ctx, makeItems(5)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if local.calls.Load() != 0 {
		t.Fatal("un pedido cancelado por el cliente no va al local")
	}
	// Y no cuenta como falla del remoto: no queda en pausa.
	remote.respond = nil
	if _, stats, err := service.Infer(context.Background(), makeItems(5)); err != nil || stats.RemoteCalls != 1 {
		t.Fatalf("err %v, stats %+v", err, stats)
	}
}

func TestRemotoConTimeoutPropioHaceRespaldo(t *testing.T) {
	local := &scripted{}
	remote := &scripted{respond: func(ctx context.Context, _ []provider.Item) ([]provider.Output, error) {
		<-ctx.Done()
		return nil, fmt.Errorf("%w: timeout", provider.ErrUnavailable)
	}}
	service := newRemoteService(local, remote, 500)
	service.remoteTimeout = 20 * time.Millisecond
	results, _, err := service.Infer(context.Background(), makeItems(5))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 5)
	if local.calls.Load() != 1 {
		t.Fatalf("llamadas locales %d", local.calls.Load())
	}
}

func TestRemotoConPanic_HaceRespaldo(t *testing.T) {
	local := &scripted{}
	remote := &scripted{respond: func(context.Context, []provider.Item) ([]provider.Output, error) { panic("boom") }}
	results, _, err := newRemoteService(local, remote, 500).Infer(context.Background(), makeItems(5))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 5)
}

func TestInferLocalNoTocaElRemoto(t *testing.T) {
	local, remote := &scripted{}, &scripted{}
	service := newRemoteService(local, remote, 500)
	results, stats, err := service.InferLocal(context.Background(), makeItems(10))
	if err != nil {
		t.Fatal(err)
	}
	assertValidInOrder(t, results, 10)
	if remote.calls.Load() != 0 || local.calls.Load() != 2 || stats.RemoteCalls != 0 {
		t.Fatalf("remoto %d, local %d, stats %+v", remote.calls.Load(), local.calls.Load(), stats)
	}
	if service.gate.Used() != 0 {
		t.Fatal("InferLocal no gasta cuota")
	}
}

func TestRemotoSinHabilitar_InferEsInferLocal(t *testing.T) {
	local := &scripted{}
	_, stats, err := newService(local, 5, 2, time.Second).Infer(context.Background(), makeItems(10))
	if err != nil || local.calls.Load() != 2 || stats.RemoteCalls != 0 {
		t.Fatalf("err %v, local %d, stats %+v", err, local.calls.Load(), stats)
	}
}
