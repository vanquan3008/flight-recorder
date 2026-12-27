package incidents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestIncidentHasAnOwnerAndNotesIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	incidentID, actorID := resolvedIncident(t, database, scope, time.Now().UTC().Add(-time.Minute))
	actor, member := auth.Actor{UserID: actorID}, pgtest.User(t, database)
	assign := func(userID string) (incident.Incident, error) {
		return database.AssignIncident(t.Context(), scope.ProjectID, scope.EnvironmentID, incidentID, userID, actor)
	}

	if _, err := assign(member.ID); !errors.Is(err, incident.ErrInvalidAssignee) {
		t.Fatalf("assigning someone outside the project: %v", err)
	}
	if err := database.AddMember(t.Context(), scope.ProjectID, member.ID, auth.RoleUser, actor); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second changes nothing
		if record, err := assign(member.ID); err != nil || record.Assignee == nil || record.Assignee.ID != member.ID || record.Assignee.DisplayName != "Test actor" {
			t.Fatalf("assigned = %+v, %v", record.Assignee, err)
		}
	}
	note, err := database.AddIncidentNote(t.Context(), scope.ProjectID, scope.EnvironmentID, incidentID, "rolled back 1.4.2", actor)
	if err != nil || note.Actor.DisplayName != "Test actor" {
		t.Fatalf("note = %+v, %v", note, err)
	}

	count := func(filter incident.Filter) int {
		filter.EnvironmentID, filter.Limit = scope.EnvironmentID, 10
		records, err := database.ListIncidents(t.Context(), scope.ProjectID, filter)
		if err != nil {
			t.Fatal(err)
		}
		return len(records)
	}
	if mine, others, nobody := count(incident.Filter{AssigneeID: member.ID}), count(incident.Filter{AssigneeID: actorID}), count(incident.Filter{Unassigned: true}); mine != 1 || others != 0 || nobody != 0 {
		t.Fatalf("mine %d, others %d, nobody %d", mine, others, nobody)
	}
	if record, err := assign(""); err != nil || record.Assignee != nil || count(incident.Filter{Unassigned: true}) != 1 {
		t.Fatalf("unassigned = %+v, %v", record.Assignee, err)
	}

	page, err := database.ListIncidentActivity(t.Context(), scope.ProjectID, scope.EnvironmentID, incidentID, 1, time.Time{}, "")
	if err != nil || len(page) != 2 || page[0].Kind != incident.ActivityAssigned || page[0].Assignee != nil {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	rest, err := database.ListIncidentActivity(t.Context(), scope.ProjectID, scope.EnvironmentID, incidentID, 10, page[0].CreatedAt, page[0].ID)
	if err != nil || len(rest) != 2 || rest[0].ID != note.ID || rest[0].Body != "rolled back 1.4.2" || rest[1].Assignee.ID != member.ID {
		t.Fatalf("second page = %+v, %v", rest, err)
	}

	// Another environment of the project sees none of it.
	const elsewhere = "01900000-0000-7000-8000-0000000000ee"
	if _, err := database.AddIncidentNote(t.Context(), scope.ProjectID, elsewhere, incidentID, "x", actor); !errors.Is(err, incident.ErrNotFound) {
		t.Fatalf("a note from another environment: %v", err)
	}
	if _, err := database.AssignIncident(t.Context(), scope.ProjectID, elsewhere, incidentID, "", actor); !errors.Is(err, incident.ErrNotFound) {
		t.Fatalf("assigning from another environment: %v", err)
	}
}
