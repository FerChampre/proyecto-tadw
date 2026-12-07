// Package concurrency provee el semáforo global compartido entre inferencia y traducción.
package concurrency

import "context"

// Semaphore limita la cantidad de llamadas simultáneas en curso hacia el proveedor LLM.
type Semaphore struct {
	slots chan struct{}
}

// NewSemaphore crea un semáforo con capacidad limit (mínimo 1).
func NewSemaphore(limit int) *Semaphore {
	if limit < 1 {
		limit = 1
	}
	return &Semaphore{slots: make(chan struct{}, limit)}
}

// Acquire toma un slot disponible o aborta si el contexto se cancela mientras espera.
func (s *Semaphore) Acquire(ctx context.Context) error {
	select {
	case s.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Release libera el slot tomado previamente con Acquire.
func (s *Semaphore) Release() {
	<-s.slots
}
