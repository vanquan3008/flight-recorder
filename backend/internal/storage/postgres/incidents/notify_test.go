package incidents

import (
	"encoding/json"
	"testing"
)

func TestNewIncidentOpenedEventFreshAndReopened(t *testing.T) {
	freshKey, freshPayload := newIncidentOpenedEvent("env-1", "inc-1", "checkout", "High 5xx", "HIGH", "")
	if freshKey != "opened:inc-1" {
		t.Fatalf("expected fresh key opened:inc-1, got %q", freshKey)
	}
	freshRaw, err := json.Marshal(freshPayload)
	if err != nil {
		t.Fatalf("marshal fresh payload: %v", err)
	}
	var freshMap map[string]any
	if err := json.Unmarshal(freshRaw, &freshMap); err != nil {
		t.Fatalf("unmarshal fresh payload: %v", err)
	}
	if _, hasReopened := freshMap["reopened"]; hasReopened {
		t.Fatalf("fresh incident payload must omit reopened: %#v", freshMap)
	}
	if _, hasPrev := freshMap["previous_status"]; hasPrev {
		t.Fatalf("fresh incident payload must omit previous_status: %#v", freshMap)
	}
	if freshMap["incident_id"] != "inc-1" || freshMap["environment_id"] != "env-1" || freshMap["service"] != "checkout" {
		t.Fatalf("unexpected fresh payload fields: %#v", freshMap)
	}

	reopenKey, reopenPayload := newIncidentOpenedEvent("env-1", "inc-1", "checkout", "High 5xx", "HIGH", "reopen-42")
	if reopenKey != "reopen-42" {
		t.Fatalf("expected reopen key reopen-42, got %q", reopenKey)
	}
	if !reopenPayload.Reopened || reopenPayload.PreviousStatus != "RESOLVED" {
		t.Fatalf("expected reopened=true and previous_status=RESOLVED, got %#v", reopenPayload)
	}
}

func TestIncidentStatusPayloadSerialization(t *testing.T) {
	raw, err := json.Marshal(incidentStatusPayload{
		IncidentID:     "inc-2",
		EnvironmentID:  "env-prod",
		PreviousStatus: "OPEN",
		Status:         "RESOLVED",
		ActorUserID:    "user-9",
	})
	if err != nil {
		t.Fatalf("marshal status payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal status payload: %v", err)
	}
	if decoded["incident_id"] != "inc-2" ||
		decoded["environment_id"] != "env-prod" ||
		decoded["previous_status"] != "OPEN" ||
		decoded["status"] != "RESOLVED" ||
		decoded["actor_user_id"] != "user-9" {
		t.Fatalf("unexpected status payload: %#v", decoded)
	}
}
