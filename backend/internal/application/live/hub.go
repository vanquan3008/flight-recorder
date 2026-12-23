// Package live distributes persisted telemetry to bounded, process-local subscribers.
package live

import (
	"fmt"
	"sync"
	"time"

	"github.com/vanquan3008/tracepilot/internal/admission"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
)

const maxSubscribers = 256

type Event struct {
	Type          string `json:"type"` // "log" | "incident"
	ProjectID     string `json:"project_id"`
	EnvironmentID string `json:"environment_id"`
	Payload       any    `json:"payload"`
}

type streamSubscriber struct {
	projectID      string
	environmentID  string
	channel        chan Event
	releaseProject func()
}

func (sub *streamSubscriber) receives(projectID, environmentID string) bool {
	return sub.projectID == projectID && (sub.environmentID == "" || sub.environmentID == environmentID)
}

type Hub struct {
	mutex       sync.RWMutex
	subscribers map[string]*streamSubscriber
	nextID      uint64
	done        chan struct{}
	closed      bool
	projects    *admission.Projects
	onDrop      func(int)
}

func NewHub(onDrop ...func(int)) *Hub {
	hub := &Hub{
		subscribers: make(map[string]*streamSubscriber),
		done:        make(chan struct{}),
		projects:    admission.NewProjects(maxSubscribers),
	}
	if len(onDrop) > 0 {
		hub.onDrop = onDrop[0]
	}
	return hub
}

func (hub *Hub) Subscribe(projectID, environmentID string) (<-chan Event, func(), bool) {
	hub.mutex.Lock()
	if hub.closed || len(hub.subscribers) >= maxSubscribers {
		hub.mutex.Unlock()
		return nil, nil, false
	}
	release, allowed := hub.projects.TryAcquire(projectID, 1)
	if !allowed {
		hub.mutex.Unlock()
		return nil, nil, false
	}
	hub.nextID++
	subID := fmt.Sprint(hub.nextID)
	ch := make(chan Event, 64)
	hub.subscribers[subID] = &streamSubscriber{
		projectID: projectID, environmentID: environmentID, channel: ch, releaseProject: release,
	}
	hub.mutex.Unlock()

	unsubscribe := func() {
		hub.mutex.Lock()
		if sub, found := hub.subscribers[subID]; found {
			delete(hub.subscribers, subID)
			sub.releaseProject()
		}
		hub.mutex.Unlock()
	}

	return ch, unsubscribe, true
}

func (hub *Hub) Close() {
	hub.mutex.Lock()
	if !hub.closed {
		hub.closed = true
		close(hub.done)
	}
	hub.mutex.Unlock()
}

func (hub *Hub) Broadcast(event Event) {
	hub.mutex.RLock()
	defer hub.mutex.RUnlock()

	if hub.closed {
		return
	}
	for _, sub := range hub.subscribers {
		if sub.receives(event.ProjectID, event.EnvironmentID) {
			select {
			case sub.channel <- event:
			default:
				dropped := 1
				// Replace one queued event with an explicit gap; ingestion never waits.
				select {
				case previous := <-sub.channel:
					if previous.Type != "gap" {
						dropped++
					}
				default:
				}
				if hub.onDrop != nil {
					hub.onDrop(dropped)
				}
				select {
				case sub.channel <- Event{Type: "gap", ProjectID: event.ProjectID, EnvironmentID: event.EnvironmentID, Payload: map[string]string{"reason": "slow_consumer"}}:
				default:
				}
			}
		}
	}
}

// watched reports whether a stream would receive the environment's events.
func (hub *Hub) watched(projectID, environmentID string) bool {
	hub.mutex.RLock()
	defer hub.mutex.RUnlock()
	for _, sub := range hub.subscribers {
		if sub.receives(projectID, environmentID) {
			return true
		}
	}
	return false
}

// BroadcastEvents converts and sends only what somebody watches: it runs for every stored batch,
// before the batch is acknowledged, and usually nobody does.
func (hub *Hub) BroadcastEvents(events []telemetry.Event) {
	var project, environment string
	var watched bool
	for index, event := range events {
		if index == 0 || event.ProjectID != project || event.EnvironmentID != environment {
			project, environment = event.ProjectID, event.EnvironmentID
			watched = hub.watched(project, environment)
		}
		if !watched {
			continue
		}
		if event.Signal == telemetry.SignalLog || event.Type == telemetry.EventLog {
			record, err := query.LogRecordOf(event)
			if err != nil {
				continue
			}
			hub.Broadcast(Event{
				Type:          "log",
				ProjectID:     event.ProjectID,
				EnvironmentID: event.EnvironmentID,
				Payload:       record,
			})
		}
		if incident.Candidate(event) {
			hub.Broadcast(Event{
				Type:          "incident",
				ProjectID:     event.ProjectID,
				EnvironmentID: event.EnvironmentID,
				Payload: map[string]any{
					"event_id":      event.ID,
					"service_name":  event.ServiceName,
					"title":         event.Operation,
					"severity":      "ERROR",
					"error_type":    event.ErrorType,
					"error_message": event.ErrorMessage,
					"occurred_at":   event.Timestamp.Format(time.RFC3339Nano),
					"trace_id":      event.TraceID,
				},
			})
		}
	}
}

func (hub *Hub) Done() <-chan struct{} { return hub.done }
