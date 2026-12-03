package incidents

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/outbox"
)

type incidentOpenedPayload struct {
	IncidentID     string `json:"incident_id"`
	EnvironmentID  string `json:"environment_id"`
	Service        string `json:"service"`
	Title          string `json:"title"`
	Severity       string `json:"severity"`
	Reopened       bool   `json:"reopened,omitempty"`
	PreviousStatus string `json:"previous_status,omitempty"`
}

type incidentStatusPayload struct {
	IncidentID     string `json:"incident_id"`
	EnvironmentID  string `json:"environment_id"`
	PreviousStatus string `json:"previous_status"`
	Status         string `json:"status"`
	ActorUserID    string `json:"actor_user_id"`
}

// EnqueueIncidentOpened queues a durable webhook delivery for a newly opened or reopened incident.
func EnqueueIncidentOpened(ctx context.Context, transaction pgx.Tx, projectID, environmentID, incidentID, service, title, severity, reopenID string) error {
	eventKey, payload := newIncidentOpenedEvent(environmentID, incidentID, service, title, severity, reopenID)
	return outbox.EnqueueDeliveries(ctx, transaction, projectID, "incident.opened", eventKey, payload)
}

func newIncidentOpenedEvent(environmentID, incidentID, service, title, severity, reopenID string) (string, incidentOpenedPayload) {
	payload := incidentOpenedPayload{
		IncidentID:    incidentID,
		EnvironmentID: environmentID,
		Service:       service,
		Title:         title,
		Severity:      severity,
	}
	eventKey := "opened:" + incidentID
	if reopenID != "" {
		payload.Reopened = true
		payload.PreviousStatus = "RESOLVED"
		eventKey = reopenID
	}
	return eventKey, payload
}
