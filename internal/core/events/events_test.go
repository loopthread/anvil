package events

import (
	"testing"
	"time"
)

func TestPublishFanOut(t *testing.T) {
	bus := New()
	a := bus.Subscribe("topic", 4)
	b := bus.Subscribe("topic", 4)
	other := bus.Subscribe("other", 4)
	bus.Publish("topic", "hello")
	for _, ch := range []<-chan Event{a, b} {
		select {
		case ev := <-ch:
			if ev.Topic != "topic" || ev.Data != "hello" {
				t.Fatalf("event = %+v", ev)
			}
		case <-time.After(time.Second):
			t.Fatal("event not delivered")
		}
	}
	select {
	case ev := <-other:
		t.Fatalf("unexpected event on another topic: %+v", ev)
	default:
	}
}

func TestPublishDoesNotBlockOnFullSubscriber(t *testing.T) {
	bus := New()
	ch := bus.Subscribe("topic", 1)
	bus.Publish("topic", 1) // fills the buffer
	done := make(chan struct{})
	go func() {
		bus.Publish("topic", 2) // dropped, must not block
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on a full subscriber")
	}
	if ev := <-ch; ev.Data != 1 {
		t.Fatalf("first event = %+v", ev)
	}
	select {
	case ev := <-ch:
		t.Fatalf("dropped event was delivered: %+v", ev)
	default:
	}
}

func TestUnsubscribe(t *testing.T) {
	bus := New()
	kept := bus.Subscribe("topic", 4)
	removed := bus.Subscribe("topic", 4)
	bus.Unsubscribe("topic", removed)
	bus.Unsubscribe("topic", removed) // repeated calls are no-ops
	bus.Unsubscribe("missing", kept)
	bus.Publish("topic", "hello")
	for _, ch := range []<-chan Event{kept} {
		select {
		case ev := <-ch:
			if ev.Data != "hello" {
				t.Fatalf("event = %+v", ev)
			}
		case <-time.After(time.Second):
			t.Fatal("event not delivered to a remaining subscriber")
		}
	}
	select {
	case ev := <-removed:
		t.Fatalf("event delivered to an unsubscribed channel: %+v", ev)
	default:
	}
}

func TestPublishWithoutSubscribers(t *testing.T) {
	bus := New()
	bus.Publish("nobody", "cares") // must not panic
}
