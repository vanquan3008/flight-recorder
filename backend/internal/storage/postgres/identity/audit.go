package identity

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// ListAuditEvents returns a project's control-plane history, newest first.
func (store *IdentityStore) ListAuditEvents(ctx context.Context, projectID string, filter auth.AuditFilter) ([]auth.AuditEvent, error) {
	rows, err := store.queries.ListAuditEvents(ctx, sqlcstore.ListAuditEventsParams{
		Action: pgvalue.OrNil(filter.Action), ActorUserID: pgvalue.OrNil(filter.ActorUserID), FromTime: pgvalue.TimeOrNil(filter.From), ToTime: pgvalue.TimeOrNil(filter.To),
		ProjectID: &projectID, Before: pgvalue.TimeOrNil(filter.Before), CursorID: pgvalue.OrNil(filter.CursorID), RowLimit: pgvalue.PageLimit(filter.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	return auditEvents(rows)
}

// ListPlatformAuditEvents returns the changes that belong to no project, such as account
// administration, newest first. Project changes stay in each project's history.
func (store *IdentityStore) ListPlatformAuditEvents(ctx context.Context, filter auth.AuditFilter) ([]auth.AuditEvent, error) {
	rows, err := store.queries.ListPlatformAuditEvents(ctx, sqlcstore.ListPlatformAuditEventsParams{
		Action: pgvalue.OrNil(filter.Action), ActorUserID: pgvalue.OrNil(filter.ActorUserID), FromTime: pgvalue.TimeOrNil(filter.From), ToTime: pgvalue.TimeOrNil(filter.To),
		Before: pgvalue.TimeOrNil(filter.Before), CursorID: pgvalue.OrNil(filter.CursorID), RowLimit: pgvalue.PageLimit(filter.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list platform audit events: %w", err)
	}
	projectRows := make([]sqlcstore.ListAuditEventsRow, len(rows))
	for index, row := range rows {
		projectRows[index] = sqlcstore.ListAuditEventsRow{
			ID: row.ID, ActorUserID: row.ActorUserID, Action: row.Action, TargetType: row.TargetType, TargetID: row.TargetID,
			Detail: row.Detail, CreatedAt: row.CreatedAt, RequestID: row.RequestID, ClientIP: row.ClientIP, UserAgent: row.UserAgent,
		}
	}
	return auditEvents(projectRows)
}

// RecordExport notes that somebody took data out. An empty projectID puts it in the platform trail.
func (store *IdentityStore) RecordExport(ctx context.Context, projectID string, actor auth.Actor, kind string, detail map[string]any) error {
	return recordAudit(ctx, store.queries, projectID, actor, kind+".exported", "export", kind, detail)
}

func auditEvents(rows []sqlcstore.ListAuditEventsRow) ([]auth.AuditEvent, error) {
	events := make([]auth.AuditEvent, 0, len(rows))
	for _, row := range rows {
		event := auth.AuditEvent{
			ID: row.ID, Action: row.Action, TargetType: row.TargetType, TargetID: row.TargetID, CreatedAt: row.CreatedAt,
			ProjectID: pgvalue.StringOrEmpty(row.ProjectID), ActorUserID: pgvalue.StringOrEmpty(row.ActorUserID),
			RequestID: row.RequestID, ClientIP: row.ClientIP, UserAgent: row.UserAgent,
		}
		if err := json.Unmarshal(row.Detail, &event.Detail); err != nil {
			return nil, fmt.Errorf("decode audit detail: %w", err)
		}
		events = append(events, event)
	}
	return events, nil
}
