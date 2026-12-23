package live

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestStreamHubSubscribeAndBroadcast(t *testing.T) {
	hub := NewHub()
	projectID := "proj-1"
	envID := "env-1"

	events, unsubscribe, admitted := hub.Subscribe(projectID, envID)
	if !admitted {
		t.Fatal("stream subscription was rejected")
	}
	defer unsubscribe()

	testEvent := Event{
		Type:          "log",
		ProjectID:     projectID,
		EnvironmentID: envID,
		Payload:       map[string]string{"message": "hello streaming"},
	}

	hub.Broadcast(testEvent)

	select {
	case received := <-events:
		if received.Type != "log" {
			t.Fatalf("expected log, got %s", received.Type)
		}
		if received.ProjectID != projectID {
			t.Fatalf("expected project %s, got %s", projectID, received.ProjectID)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for stream event")
	}
}

func TestLiveLogKeepsTheFullResponseContract(t *testing.T) {
	hub := NewHub()
	events, stop, _ := hub.Subscribe("project", "environment")
	defer stop()
	at := time.Now().UTC()
	hub.BroadcastEvents([]telemetry.Event{{ID: "full", Signal: telemetry.SignalLog, ProjectID: "project", EnvironmentID: "environment",
		Timestamp: at, ObservedTimestamp: at, LogBody: "message", ScopeName: "logger", ScopeVersion: "1", DroppedAttributes: 3,
		RecordAttributes: map[string]any{"retry": 2}, ScopeAttributes: map[string]any{"enabled": true}}})
	record := (<-events).Payload.(query.LogRecord)
	var attributes map[string]string
	if err := json.Unmarshal(record.Attributes, &attributes); err != nil {
		t.Fatal(err)
	}
	if record.ObservedAt == nil || record.ScopeName != "logger" || record.DroppedAttributesCount != 3 || attributes["retry"] != "2" || string(record.ScopeAttributes) != `{"enabled":"true"}` {
		t.Fatalf("incomplete live record: %+v", record)
	}
}

func TestSlowSubscriberReceivesAnExplicitGap(t *testing.T) {
	hub := NewHub()
	events, stop, _ := hub.Subscribe("project", "environment")
	defer stop()
	for range 65 {
		hub.Broadcast(Event{Type: "log", ProjectID: "project", EnvironmentID: "environment"})
	}
	for range 64 {
		if (<-events).Type == "gap" {
			return
		}
	}
	t.Fatal("overflow silently discarded events")
}

func TestStreamUsesSeverityNumberForLogAndIncident(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	events, stop, _ := hub.Subscribe("project", "environment")
	defer stop()
	hub.BroadcastEvents([]telemetry.Event{{ID: "error", ProjectID: "project", EnvironmentID: "environment",
		Signal: telemetry.SignalLog, Timestamp: time.Now(), Severity: "custom", SeverityNumber: 20}})
	for _, kind := range []string{"log", "incident"} {
		select {
		case event := <-events:
			if event.Type != kind {
				t.Fatalf("got %s want %s", event.Type, kind)
			}
			if kind == "log" && event.Payload.(query.LogRecord).SeverityNumber != int32(20) {
				t.Fatal("live log lost severity number")
			}
		default:
			t.Fatalf("missing %s event for a numeric error severity", kind)
		}
	}
}

func TestStreamHubBroadcastEvents(t *testing.T) {
	hub := NewHub()
	projectID := "proj-2"
	envID := "env-2"

	events, unsubscribe, admitted := hub.Subscribe(projectID, envID)
	if !admitted {
		t.Fatal("stream subscription was rejected")
	}
	defer unsubscribe()

	hub.BroadcastEvents([]telemetry.Event{
		{
			ID:            "ev-1",
			ProjectID:     projectID,
			Environment:   "staging",
			EnvironmentID: envID,
			ServiceName:   "checkout",
			Signal:        telemetry.SignalLog,
			Timestamp:     time.Now(),
			Severity:      "INFO",
			LogBody:       "user clicked buy",
		},
		{
			ID:            "ev-2",
			ProjectID:     projectID,
			Environment:   "staging",
			EnvironmentID: envID,
			ServiceName:   "payment",
			Signal:        telemetry.SignalTrace,
			Timestamp:     time.Now(),
			Status:        "ERROR",
			ErrorType:     "PaymentTimeout",
		},
	})

	receivedCount := 0
	for receivedCount < 2 {
		select {
		case ev := <-events:
			receivedCount++
			if ev.ProjectID != projectID {
				t.Fatalf("expected project %s, got %s", projectID, ev.ProjectID)
			}
			if ev.EnvironmentID != envID {
				t.Fatalf("expected environment ID %s, got %s", envID, ev.EnvironmentID)
			}
			if ev.Type == "log" {
				payload, ok := ev.Payload.(query.LogRecord)
				if !ok || string(payload.Body) != `"user clicked buy"` {
					t.Fatalf("log body = %#v", ev.Payload)
				}
			}
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("expected 2 events, got %d", receivedCount)
		}
	}
}

func TestStreamHubDoesNotCrossEnvironment(t *testing.T) {
	hub := NewHub()
	events, unsubscribe, admitted := hub.Subscribe("project", "production-id")
	if !admitted {
		t.Fatal("stream subscription was rejected")
	}
	defer unsubscribe()

	hub.Broadcast(Event{ProjectID: "project", EnvironmentID: "staging-id"})
	hub.Broadcast(Event{ProjectID: "other-project", EnvironmentID: "production-id"})
	hub.Broadcast(Event{ProjectID: "project"})
	select {
	case event := <-events:
		t.Fatalf("received event from another or unknown environment: %+v", event)
	default:
	}
}

func TestSlowSubscriberDoesNotBlockIngestion(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	events, unsubscribe, admitted := hub.Subscribe("project", "environment")
	if !admitted {
		t.Fatal("stream subscription was rejected")
	}
	defer unsubscribe()
	done := make(chan struct{})
	go func() {
		for range 1000 {
			hub.Broadcast(Event{ProjectID: "project", EnvironmentID: "environment"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("an unread subscriber blocked telemetry ingestion")
	}
	if len(events) == 0 {
		t.Fatal("subscriber received no buffered telemetry")
	}
}

func TestUnsubscribeStopsDeliveryAndReleasesCapacity(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	events, stop, admitted := hub.Subscribe("project", "environment")
	if !admitted {
		t.Fatal("stream subscription was rejected")
	}
	stop()
	stop()
	hub.Broadcast(Event{ProjectID: "project", EnvironmentID: "environment"})
	select {
	case event := <-events:
		t.Fatalf("unsubscribed client received %+v", event)
	default:
	}
	for index := range maxSubscribers {
		if _, _, admitted := hub.Subscribe(fmt.Sprint(index%4), "environment"); !admitted {
			t.Fatal("unsubscribe did not release capacity")
		}
	}
}

func TestStreamHubBoundsSubscribers(t *testing.T) {
	hub := NewHub()
	unsubscribe := make([]func(), 0, maxSubscribers)
	for index := range maxSubscribers {
		_, stop, admitted := hub.Subscribe(fmt.Sprint(index%4), "environment")
		if !admitted {
			t.Fatal("subscription was rejected before reaching the limit")
		}
		unsubscribe = append(unsubscribe, stop)
	}
	if _, _, admitted := hub.Subscribe("project", "environment"); admitted {
		t.Fatal("subscription exceeded the configured limit")
	}
	for _, stop := range unsubscribe {
		stop()
	}
}

func TestStreamHubCloseRejectsNewSubscribers(t *testing.T) {
	hub := NewHub()
	hub.Close()
	if _, _, admitted := hub.Subscribe("project", "environment"); admitted {
		t.Fatal("closed stream hub admitted a new subscriber")
	}
	select {
	case <-hub.done:
	default:
		t.Fatal("closing the stream hub did not signal subscribers")
	}
}

func TestUnwatchedBatchesAreNotConverted(t *testing.T) {
	hub := NewHub()
	_, stop, _ := hub.Subscribe("project", "other-environment")
	defer stop()
	batch := make([]telemetry.Event, 100)
	for index := range batch {
		batch[index] = telemetry.Event{Signal: telemetry.SignalLog, ProjectID: "project", EnvironmentID: "environment", LogBody: "message"}
	}
	if allocations := testing.AllocsPerRun(10, func() { hub.BroadcastEvents(batch) }); allocations != 0 {
		t.Fatalf("an unwatched batch made %.0f allocations", allocations)
	}
}

// One batch can hold several environments; each stream still gets exactly its own.
func TestMixedBatchReachesOnlyTheWatchedEnvironment(t *testing.T) {
	hub := NewHub()
	events, stop, _ := hub.Subscribe("project", "watched")
	defer stop()
	var batch []telemetry.Event
	for index, environment := range []string{"ignored", "watched", "ignored", "watched"} {
		batch = append(batch, telemetry.Event{ID: fmt.Sprint(index), Signal: telemetry.SignalLog, ProjectID: "project", EnvironmentID: environment})
	}
	hub.BroadcastEvents(batch)
	for _, want := range []string{"1", "3"} {
		if record := (<-events).Payload.(query.LogRecord); record.EventID != want {
			t.Fatalf("received %s, want %s", record.EventID, want)
		}
	}
	if len(events) != 0 {
		t.Fatal("a stream received another environment's log")
	}
}
