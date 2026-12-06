package events

import "sync"

// Event represents a published message.
type Event struct {
	Topic string
	Data  any
}

// Bus is a minimal in-process pub/sub bus.
type Bus struct {
	mu   sync.RWMutex
	subs map[string][]chan Event
}

func New() *Bus { return &Bus{subs: map[string][]chan Event{}} }

func (b *Bus) Subscribe(topic string, buf int) <-chan Event {
	ch := make(chan Event, buf)
	b.mu.Lock()
	b.subs[topic] = append(b.subs[topic], ch)
	b.mu.Unlock()
	return ch
}

func (b *Bus) Publish(topic string, data any) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs[topic] {
		select {
		case ch <- Event{Topic: topic, Data: data}:
		default:
		}
	}
}
