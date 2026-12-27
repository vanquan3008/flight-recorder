package apitest

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
)

type retentionBackend struct {
	authOnlyBackend
	hours   *int32
	project string
	updates int
}

func (backend *retentionBackend) GetProjectRetention(context.Context, string) (*int32, error) {
	return backend.hours, nil
}

func (backend *retentionBackend) UpdateProjectRetention(_ context.Context, project string, hours *int32, _ auth.Actor) error {
	backend.project, backend.hours = project, hours
	backend.updates++
	return nil
}

func TestProjectRetentionRequiresOwnerToSetOrInherit(t *testing.T) {
	backend := &retentionBackend{}
	router := apiRouter(newTestServerWith(backend, func(configuration *config.Config) {
		configuration.Storage.Retention.MaxAge = 7 * 24 * time.Hour
	}))
	path := "/api/v1/projects/" + testProjectIDForRoutes + "/retention"
	if res := call(router, http.MethodPut, path, `{"retention_days":3}`, "user"); res.Code != http.StatusForbidden {
		t.Fatalf("non-owner changed policy: %d %s", res.Code, res.Body)
	}
	for _, body := range []string{`{}`, `{"retention_days":0}`, `{"retention_days":106752}`, `{"retention_days":3.5}`,
		`{"retention_hours":5}`, `{"retention_days":null,"retention_hours":5}`, `{"retention_days":1,"retention_hours":24}`, `{"retention_days":1,"retention_hours":-1}`} {
		if res := call(router, http.MethodPut, path, body, "owner"); res.Code != http.StatusBadRequest {
			t.Fatalf("invalid policy accepted: %s → %d %s", body, res.Code, res.Body)
		}
	}
	if backend.updates != 0 {
		t.Fatalf("invalid requests reached the store: %d", backend.updates)
	}
	if res := call(router, http.MethodPut, path, `{"retention_days":30}`, "owner"); res.Code != http.StatusOK {
		t.Fatalf("setting policy failed: %d %s", res.Code, res.Body)
	}
	if backend.project != testProjectIDForRoutes || backend.hours == nil || *backend.hours != 30*24 {
		t.Fatalf("wrong persisted policy: %+v", backend)
	}
	var policy struct {
		Days              *int32 `json:"retention_days"`
		Hours             int32  `json:"retention_hours"`
		DefaultAgeSeconds int64  `json:"default_age_seconds"`
	}
	res := call(router, http.MethodGet, path, "", "user")
	if err := json.Unmarshal(res.Body.Bytes(), &policy); res.Code != http.StatusOK || err != nil || policy.Days == nil || *policy.Days != 30 || policy.Hours != 0 || policy.DefaultAgeSeconds != 604800 {
		t.Fatalf("wrong policy shown to project member: %d %s", res.Code, res.Body)
	}
	res = call(router, http.MethodPut, path, `{"retention_days":0,"retention_hours":6}`, "owner")
	if err := json.Unmarshal(res.Body.Bytes(), &policy); res.Code != http.StatusOK || err != nil || *backend.hours != 6 || *policy.Days != 0 || policy.Hours != 6 {
		t.Fatalf("a policy shorter than a day failed: %d %s", res.Code, res.Body)
	}
	if res := call(router, http.MethodPut, path, `{"retention_days":null}`, "owner"); res.Code != http.StatusOK || backend.hours != nil {
		t.Fatalf("restoring the default failed: %d %s", res.Code, res.Body)
	}
}
