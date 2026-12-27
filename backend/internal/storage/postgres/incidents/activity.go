package incidents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// AssignIncident gives the incident to a member of its project, or to nobody when assigneeID is empty.
// Assigning it to the person who already has it changes nothing and leaves no entry.
func (store *IncidentStore) AssignIncident(ctx context.Context, projectID, environmentID, incidentID, assigneeID string, actor auth.Actor) (incident.Incident, error) {
	assignError := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		queries := store.queries.WithTx(transaction)
		current, lockError := queries.LockIncidentAssignee(ctx, sqlcstore.LockIncidentAssigneeParams{ProjectID: projectID, EnvironmentID: environmentID, ID: incidentID})
		if errors.Is(lockError, pgx.ErrNoRows) {
			return incident.ErrNotFound
		}
		if lockError != nil {
			return lockError
		}
		if pgvalue.StringOrEmpty(current) == assigneeID {
			return nil
		}
		if assigneeID != "" {
			allowed, checkError := queries.CanWorkInProject(ctx, sqlcstore.CanWorkInProjectParams{ProjectID: projectID, UserID: assigneeID})
			if checkError != nil {
				return checkError
			}
			if !allowed {
				return incident.ErrInvalidAssignee
			}
		}
		now := time.Now().UTC()
		if setError := queries.SetIncidentAssignee(ctx, sqlcstore.SetIncidentAssigneeParams{
			ProjectID: projectID, ID: incidentID, AssigneeUserID: pgvalue.OrNil(assigneeID), ChangedAt: now,
		}); setError != nil {
			return setError
		}
		_, _, insertError := insertActivity(ctx, queries, sqlcstore.InsertIncidentActivityParams{
			ProjectID: projectID, IncidentID: incidentID, Kind: incident.ActivityAssigned,
			ActorUserID: pgvalue.OrNil(actor.UserID), AssigneeUserID: pgvalue.OrNil(assigneeID), CreatedAt: now,
		})
		return insertError
	})
	if assignError != nil {
		return incident.Incident{}, fmt.Errorf("assign incident: %w", assignError)
	}
	return store.GetIncident(ctx, projectID, environmentID, incidentID)
}

// AddIncidentNote appends a note. It also counts as work on the incident, so retention keeps it longer.
func (store *IncidentStore) AddIncidentNote(ctx context.Context, projectID, environmentID, incidentID, body string, actor auth.Actor) (incident.Activity, error) {
	var note incident.Activity
	noteError := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		queries := store.queries.WithTx(transaction)
		now := time.Now().UTC().Truncate(time.Microsecond)
		touched, touchError := queries.TouchIncident(ctx, sqlcstore.TouchIncidentParams{ProjectID: projectID, EnvironmentID: environmentID, ID: incidentID, ChangedAt: now})
		if touchError != nil {
			return touchError
		}
		if touched == 0 {
			return incident.ErrNotFound
		}
		id, author, insertError := insertActivity(ctx, queries, sqlcstore.InsertIncidentActivityParams{
			ProjectID: projectID, IncidentID: incidentID, Kind: incident.ActivityNote,
			ActorUserID: pgvalue.OrNil(actor.UserID), Body: body, CreatedAt: now,
		})
		note = incident.Activity{ID: id, Kind: incident.ActivityNote, Actor: &incident.Person{ID: actor.UserID, DisplayName: author}, Body: body, CreatedAt: now}
		return insertError
	})
	if noteError != nil {
		return incident.Activity{}, fmt.Errorf("add incident note: %w", noteError)
	}
	return note, nil
}

// ListIncidentActivity returns notes and assignments, newest first.
func (store *IncidentStore) ListIncidentActivity(ctx context.Context, projectID, environmentID, incidentID string, limit int, before time.Time, beforeID string) ([]incident.Activity, error) {
	rows, queryError := store.queries.ListIncidentActivity(ctx, sqlcstore.ListIncidentActivityParams{
		ProjectID: projectID, EnvironmentID: environmentID, IncidentID: incidentID,
		Before: pgvalue.TimeOrNil(before), CursorID: pgvalue.OrNil(beforeID), RowLimit: pgvalue.PageLimit(limit),
	})
	if queryError != nil {
		return nil, fmt.Errorf("list incident activity: %w", queryError)
	}
	activity := make([]incident.Activity, 0, len(rows))
	for _, row := range rows {
		activity = append(activity, incident.Activity{
			ID: row.ID, Kind: row.Kind, Actor: person(row.ActorUserID, row.ActorName), Assignee: person(row.AssigneeUserID, row.AssigneeName),
			Body: row.Body, CreatedAt: row.CreatedAt,
		})
	}
	return activity, nil
}

func insertActivity(ctx context.Context, queries *sqlcstore.Queries, entry sqlcstore.InsertIncidentActivityParams) (id, actorName string, err error) {
	if entry.ID, err = telemetry.NewUUID(); err != nil {
		return "", "", err
	}
	actorName, err = queries.InsertIncidentActivity(ctx, entry)
	return entry.ID, actorName, err
}

func person(id *string, name string) *incident.Person {
	if id == nil {
		return nil
	}
	return &incident.Person{ID: *id, DisplayName: name}
}
