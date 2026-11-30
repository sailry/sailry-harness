package moduleapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestEventBusPriorityIsolateAndRaw(t *testing.T) {
	bus := NewEventBus()
	var order []string

	bus.On(EventWorkDeliveryQueued, func(_ context.Context, payload any) error {
		order = append(order, "low")
		switch v := payload.(type) {
		case WorkDeliveryEvent:
			if v.Package != "wecom" {
				t.Fatalf("unexpected typed payload: %#v", v)
			}
		case json.RawMessage:
			if len(v) == 0 {
				t.Fatal("empty raw payload")
			}
		default:
			t.Fatalf("unexpected payload type: %#v", payload)
		}
		return nil
	}, ListenerName("low"), Priority(1))

	bus.On(EventWorkDeliveryQueued, func(_ context.Context, _ any) error {
		order = append(order, "failing-isolated")
		return errors.New("boom")
	}, ListenerName("fail"), Priority(5), Isolate())

	bus.OnRaw(EventWorkDeliveryQueued, func(_ context.Context, ev *RawEvent) error {
		order = append(order, "high-raw")
		var m map[string]any
		if err := json.Unmarshal(ev.Payload, &m); err != nil {
			return err
		}
		if m["package"] != "wecom" {
			t.Fatalf("unexpected raw payload: %s", string(ev.Payload))
		}
		return nil
	}, ListenerName("raw"), Priority(10))

	if err := bus.Emit(context.Background(), EventWorkDeliveryQueued, WorkDeliveryEvent{Package: "wecom", SourceID: "s1"}); err != nil {
		t.Fatalf("Emit failed: %v", err)
	}
	if want := []string{"high-raw", "failing-isolated", "low"}; !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}

	bus.Off(EventWorkDeliveryQueued, "raw")
	order = nil
	raw := json.RawMessage(`{"package":"wecom","source_id":"s2"}`)
	if err := bus.EmitRaw(context.Background(), EventWorkDeliveryQueued, &raw); err != nil {
		t.Fatalf("EmitRaw failed: %v", err)
	}
	if len(order) != 2 || order[0] != "failing-isolated" || order[1] != "low" {
		t.Fatalf("EmitRaw order after Off = %v", order)
	}
}
