package webhooks

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// ListWebhooks returns paginated webhook metadata. Secret material is never
// selected, so accidental JSON serialization cannot disclose it.
func (store *WebhookStore) ListWebhooks(ctx context.Context, projectID string, filter notificationdomain.WebhookFilter) ([]notificationdomain.Webhook, error) {
	rows, queryError := store.queries.ListWebhooks(ctx, sqlcstore.ListWebhooksParams{
		ProjectID: projectID,
		Before:    pgvalue.TimeOrNil(filter.Before),
		CursorID:  pgvalue.OrNil(filter.CursorID),
		RowLimit:  pgvalue.PageLimit(filter.Limit),
	})
	if queryError != nil {
		return nil, fmt.Errorf("list webhooks: %w", queryError)
	}
	webhooks := make([]notificationdomain.Webhook, 0, len(rows))
	for _, row := range rows {
		webhooks = append(webhooks, webhook(sqlcstore.GetWebhookRow(row)))
	}
	return webhooks, nil
}

func (store *WebhookStore) GetWebhook(ctx context.Context, projectID, webhookID string) (notificationdomain.Webhook, error) {
	row, queryError := store.queries.GetWebhook(ctx, sqlcstore.GetWebhookParams{ProjectID: projectID, ID: webhookID})
	if errors.Is(queryError, pgx.ErrNoRows) {
		return notificationdomain.Webhook{}, notificationdomain.ErrWebhookNotFound
	}
	if queryError != nil {
		return notificationdomain.Webhook{}, fmt.Errorf("get webhook: %w", queryError)
	}
	return webhook(row), nil
}

// GetWebhookRecord returns the decrypted signing configuration needed for an explicit probe delivery.
func (store *WebhookStore) GetWebhookRecord(ctx context.Context, projectID, webhookID string) (notificationdomain.WebhookRecord, error) {
	row, queryError := store.queries.GetWebhookRecord(ctx, sqlcstore.GetWebhookRecordParams{ProjectID: projectID, ID: webhookID})
	if errors.Is(queryError, pgx.ErrNoRows) {
		return notificationdomain.WebhookRecord{}, notificationdomain.ErrWebhookNotFound
	}
	if queryError != nil {
		return notificationdomain.WebhookRecord{}, fmt.Errorf("get webhook record: %w", queryError)
	}
	secret, decryptError := notificationdomain.DecryptSecret(store.encryptionKey, row.Secret)
	if decryptError != nil {
		return notificationdomain.WebhookRecord{}, fmt.Errorf("decrypt webhook secret: %w", decryptError)
	}
	return notificationdomain.WebhookRecord{
		ID: row.ID, ProjectID: row.ProjectID, URL: row.URL, Secret: secret,
	}, nil
}

func (store *WebhookStore) ListWebhookDeliveries(ctx context.Context, projectID string, filter notificationdomain.DeliveryFilter) ([]notificationdomain.Delivery, error) {
	status := filter.Status
	if status != "" {
		normalized, valid := notificationdomain.NormalizeDeliveryStatus(status)
		if !valid {
			return nil, fmt.Errorf("%w: unsupported delivery status %q", notificationdomain.ErrInvalidWebhook, filter.Status)
		}
		status = normalized
	}
	rows, queryError := store.queries.ListWebhookDeliveries(ctx, sqlcstore.ListWebhookDeliveriesParams{
		ProjectID: projectID,
		WebhookID: pgvalue.OrNil(filter.WebhookID),
		Status:    pgvalue.OrNil(status),
		Before:    pgvalue.TimeOrNil(filter.Before),
		CursorID:  pgvalue.OrNil(filter.CursorID),
		RowLimit:  pgvalue.PageLimit(filter.Limit),
	})
	if queryError != nil {
		return nil, fmt.Errorf("list webhook deliveries: %w", queryError)
	}
	deliveries := make([]notificationdomain.Delivery, 0, len(rows))
	for _, row := range rows {
		deliveries = append(deliveries, delivery(row))
	}
	return deliveries, nil
}

func delivery(row sqlcstore.ListWebhookDeliveriesRow) notificationdomain.Delivery {
	return notificationdomain.Delivery{
		ID: row.ID, WebhookID: row.WebhookID, EventType: row.EventType, Status: row.Status,
		Attempt: int(row.Attempt), MaxAttempts: int(row.MaxAttempts), HTTPStatus: pgvalue.IntPointer(row.HTTPStatus),
		LastError: row.LastError, NextAttemptAt: row.NextAttemptAt, CreatedAt: row.CreatedAt,
	}
}

func newWebhookSecret() (string, error) {
	token, err := auth.RandomToken(32)
	if err != nil {
		return "", fmt.Errorf("generate webhook secret: %w", err)
	}
	return "whsec_" + token, nil
}

func webhook(row sqlcstore.GetWebhookRow) notificationdomain.Webhook {
	return notificationdomain.Webhook{
		ID: row.ID, Name: row.Name, URL: row.URL, Events: row.Events,
		Enabled: row.Enabled, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
