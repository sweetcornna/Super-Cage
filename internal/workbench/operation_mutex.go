package workbench

import (
	"context"
	"sync"
)

// operationMutex lets interactive requests join the same queue as lifecycle
// jobs, without polling or leaving a goroutine waiting after a disconnect.
// Monitors still use TryLock and skip the round if someone else is waiting.
type operationMutex struct {
	once sync.Once
	held chan struct{}
}

func (m *operationMutex) queue() chan struct{} {
	m.once.Do(func() { m.held = make(chan struct{}, 1) })
	return m.held
}

func (m *operationMutex) Lock()   { m.queue() <- struct{}{} }
func (m *operationMutex) Unlock() { <-m.held }

func (m *operationMutex) TryLock() bool {
	select {
	case m.queue() <- struct{}{}:
		return true
	default:
		return false
	}
}

func (m *operationMutex) LockContext(ctx context.Context) error {
	if ctx == nil { // Internal operations without a request.
		m.Lock()
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m.queue() <- struct{}{}:
		// A cancellation and a release can both be ready.
		if err := ctx.Err(); err != nil {
			m.Unlock()
			return err
		}
		return nil
	}
}
