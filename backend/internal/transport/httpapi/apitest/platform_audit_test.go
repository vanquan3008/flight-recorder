package apitest

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

var platformAuditAt = time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)

// ListPlatformAuditEvents returns one account change.
func (backend *identityBackend) ListPlatformAuditEvents(context.Context, auth.AuditFilter) ([]auth.AuditEvent, error) {
	return []auth.AuditEvent{{
		ID: "01900000-0000-7000-8000-0000000000e1", ActorUserID: "owner", Action: "user.created", TargetType: "user",
		TargetID: "01900000-0000-7000-8000-0000000000e2", Detail: map[string]any{"email": "new@example.com"},
		CreatedAt: platformAuditAt, RequestID: "req-1", ClientIP: "203.0.113.7", UserAgent: "console/1.0",
	}}, nil
}

func TestPlatformAuditTrailIsForTheSuperAdministratorOnly(t *testing.T) {
	backend := newIdentityBackend(auth.RoleOwner)
	handler := identityServer(backend)
	if response := call(handler, http.MethodGet, "/api/v1/platform/audit-events", "", "owner"); response.Code != http.StatusForbidden {
		t.Fatalf("a project owner: status %d, want 403", response.Code)
	}

	backend.user.PlatformAdmin = true
	response := call(handler, http.MethodGet, "/api/v1/platform/audit-events?limit=10", "", "owner")
	if response.Code != http.StatusOK {
		t.Fatalf("a super administrator: status %d body %s", response.Code, response.Body)
	}
	var page struct {
		Data []auth.AuditEvent `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Data[0].Action != "user.created" || page.Data[0].ProjectID != "" || page.Data[0].ClientIP != "203.0.113.7" {
		t.Fatalf("page = %+v", page.Data)
	}
}
