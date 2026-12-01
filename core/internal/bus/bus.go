package bus

import (
	"sync"
)

type InternalBus struct {
	mu          sync.RWMutex
	subscribers []chan Event
}

func NewInternalBus() *InternalBus {
	return &InternalBus{
		subscribers: make([]chan Event, 0),
	}
}

func (b *InternalBus) Subscribe(bufferSize int) <-chan Event {
	b.mu.Lock()
	defer b.mu.Unlock()

	ch := make(chan Event, bufferSize)
	b.subscribers = append(b.subscribers, ch)
	return ch
}

func (b *InternalBus) Publish(e Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	for _, ch := range b.subscribers {

		select {
		case ch <- e:
		default:

		}
	}
}
