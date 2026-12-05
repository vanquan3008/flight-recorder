package replays

import (
	"context"
	"encoding/json"
	"testing"

	replaydomain "github.com/vanquan3008/tracepilot/internal/domain/replay"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

func TestEncodeComparisonSerializesExpectedFields(t *testing.T) {
	encoded, err := encodeComparison(replaydomain.Result{
		Reason:        "status mismatch",
		ContentType:   "application/json",
		ResponseBytes: 4096,
		BodyTruncated: true,
	})
	if err != nil {
		t.Fatalf("encodeComparison failed: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal comparison json failed: %v", err)
	}
	if decoded["reason"] != "status mismatch" ||
		decoded["content_type"] != "application/json" ||
		decoded["response_bytes"] != float64(4096) ||
		decoded["body_truncated"] != true {
		t.Fatalf("unexpected decoded payload: %#v", decoded)
	}
}

func TestFailStaleReplayExecutionsRejectsNonPositiveTimeout(t *testing.T) {
	store := &ReplayStore{}
	if _, err := store.FailStaleReplayExecutions(context.Background(), 0); err == nil {
		t.Fatal("expected error for zero timeout")
	}
	if _, err := store.FailStaleReplayExecutions(context.Background(), -1); err == nil {
		t.Fatal("expected error for negative timeout")
	}
}

func TestExecutionMapsOptionalHTTPStatus(t *testing.T) {
	status := int32(502)
	row := sqlcstore.GetReplayExecutionRow{
		ID:         "exec-1",
		IncidentID: "inc-1",
		Target:     "https://api.example/orders",
		Status:     "FAILED",
		HTTPStatus: &status,
		Comparison: []byte(`{"reason":"upstream 502"}`),
		CreatedBy:  "user-1",
	}

	got := execution(row)
	if got.ID != row.ID || got.IncidentID != row.IncidentID || got.Target != row.Target || got.Status != row.Status || got.CreatedBy != row.CreatedBy {
		t.Fatalf("unexpected mapped execution fields: %#v", got)
	}
	if got.HTTPStatus == nil || *got.HTTPStatus != 502 {
		t.Fatalf("expected widened HTTPStatus 502, got %v", got.HTTPStatus)
	}

	row.HTTPStatus = nil
	if gotNil := execution(row); gotNil.HTTPStatus != nil {
		t.Fatalf("expected nil HTTPStatus for NULL column, got %v", *gotNil.HTTPStatus)
	}
}
