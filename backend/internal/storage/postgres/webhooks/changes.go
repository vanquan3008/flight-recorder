package webhooks

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/audit"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// webhooksNameUniqueConstraint matches the PostgreSQL unique index on (project_id, name).
const webhooksNameUniqueConstraint = "webhooks_project_id_name_key"

// Every change below commits together with its audit entry. Each takes the webhook it changes,
// then who changes it, then the change.

// CreateWebhook encrypts the signing secret before it reaches PostgreSQL. An
// empty secret asks the server to generate one and return it exactly once.
func (store *WebhookStore) CreateWebhook(ctx context.Context, projectID string, actor auth.Actor, params notificationdomain.CreateWebhookParams) (notificationdomain.IssuedWebhook, error) {
	params = params.Normalize()
	if err := params.Validate(); err != nil {
		return notificationdomain.IssuedWebhook{}, err
	}
	if params.Secret == "" {
		var secretError error
		params.Secret, secretError = newWebhookSecret()
		if secretError != nil {
			return notificationdomain.IssuedWebhook{}, secretError
		}
	}
	encryptedSecret, encryptError := notificationdomain.EncryptSecret(store.encryptionKey, params.Secret)
	if encryptError != nil {
		return notificationdomain.IssuedWebhook{}, fmt.Errorf("encrypt webhook secret: %w", encryptError)
	}
	now := time.Now().UTC()
	id := telemetry.DeterministicID(now, "webhook", projectID, params.Name)
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		if err := queries.InsertWebhook(ctx, sqlcstore.InsertWebhookParams{
			ID: id, ProjectID: projectID, Name: params.Name, URL: params.URL,
			Secret: encryptedSecret, Events: params.Events, CreatedAt: now,
		}); err != nil {
			return err
		}
		return recordWebhookChange(ctx, queries, projectID, actor, "webhook.created", id, map[string]any{
			"name": params.Name, "endpoint": endpoint(params.URL), "events": params.Events, "enabled": true,
		})
	})
	if pgvalue.IsUniqueViolationOf(err, webhooksNameUniqueConstraint) {
		return notificationdomain.IssuedWebhook{}, notificationdomain.ErrNameExists
	}
	if err != nil {
		return notificationdomain.IssuedWebhook{}, fmt.Errorf("create webhook: %w", err)
	}
	return notificationdomain.IssuedWebhook{Webhook: notificationdomain.Webhook{
		ID: id, Name: params.Name, URL: params.URL, Events: params.Events,
		Enabled: true, CreatedAt: now, UpdatedAt: now,
	}, Secret: params.Secret}, nil
}

func (store *WebhookStore) UpdateWebhook(ctx context.Context, projectID, webhookID string, actor auth.Actor, params notificationdomain.UpdateWebhookParams) (notificationdomain.Webhook, error) {
	params = params.Normalize()
	if err := params.Validate(); err != nil {
		return notificationdomain.Webhook{}, err
	}
	var updated notificationdomain.Webhook
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		before, err := queries.LockWebhook(ctx, sqlcstore.LockWebhookParams{ProjectID: projectID, ID: webhookID})
		if err != nil {
			return err
		}
		row, err := queries.UpdateWebhook(ctx, sqlcstore.UpdateWebhookParams{
			ProjectID: projectID, ID: webhookID, Name: params.Name, URL: params.URL,
			Events: params.Events, Enabled: params.Enabled,
		})
		if err != nil {
			return err
		}
		updated = webhook(sqlcstore.GetWebhookRow(row))
		changes := webhookChanges(before, updated)
		if len(changes) == 0 {
			return nil // Nothing changed, so there is nothing to audit.
		}
		return recordWebhookChange(ctx, queries, projectID, actor, "webhook.updated", webhookID, map[string]any{"changes": changes})
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return notificationdomain.Webhook{}, notificationdomain.ErrWebhookNotFound
	case pgvalue.IsUniqueViolationOf(err, webhooksNameUniqueConstraint):
		return notificationdomain.Webhook{}, notificationdomain.ErrNameExists
	case err != nil:
		return notificationdomain.Webhook{}, fmt.Errorf("update webhook: %w", err)
	}
	return updated, nil
}

// DeleteWebhook removes a webhook; its delivery history is intentionally
// cascaded because it contains the outbound payload.
func (store *WebhookStore) DeleteWebhook(ctx context.Context, projectID, webhookID string, actor auth.Actor) (bool, error) {
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		before, err := queries.LockWebhook(ctx, sqlcstore.LockWebhookParams{ProjectID: projectID, ID: webhookID})
		if err != nil {
			return err
		}
		if _, err := queries.DeleteWebhook(ctx, sqlcstore.DeleteWebhookParams{ProjectID: projectID, ID: webhookID}); err != nil {
			return err
		}
		return recordWebhookChange(ctx, queries, projectID, actor, "webhook.deleted", webhookID, map[string]any{
			"name": before.Name, "endpoint": endpoint(before.URL),
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("delete webhook: %w", err)
	}
	return true, nil
}

func (store *WebhookStore) RotateWebhookSecret(ctx context.Context, projectID, webhookID string, actor auth.Actor) (string, error) {
	rawSecret, secretError := newWebhookSecret()
	if secretError != nil {
		return "", secretError
	}
	encryptedSecret, encryptError := notificationdomain.EncryptSecret(store.encryptionKey, rawSecret)
	if encryptError != nil {
		return "", fmt.Errorf("encrypt webhook secret: %w", encryptError)
	}
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		before, err := queries.LockWebhook(ctx, sqlcstore.LockWebhookParams{ProjectID: projectID, ID: webhookID})
		if err != nil {
			return err
		}
		if _, err := queries.RotateWebhookSecret(ctx, sqlcstore.RotateWebhookSecretParams{
			ProjectID: projectID, ID: webhookID, Secret: encryptedSecret,
		}); err != nil {
			return err
		}
		// The entry records that the secret changed, never the secret itself.
		return recordWebhookChange(ctx, queries, projectID, actor, "webhook.secret_rotated", webhookID, map[string]any{"name": before.Name})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", notificationdomain.ErrWebhookNotFound
	}
	if err != nil {
		return "", fmt.Errorf("rotate webhook secret: %w", err)
	}
	return rawSecret, nil
}

// RedeliverWebhook queues a finished delivery again with the same ID and payload, so that a receiver
// that did process it can recognise the repeat.
func (store *WebhookStore) RedeliverWebhook(ctx context.Context, projectID, webhookID, deliveryID string, actor auth.Actor) (notificationdomain.Delivery, error) {
	var requeued notificationdomain.Delivery
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		before, err := queries.LockWebhookDelivery(ctx, sqlcstore.LockWebhookDeliveryParams{ProjectID: projectID, WebhookID: webhookID, ID: deliveryID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return notificationdomain.ErrDeliveryNotFound
		case err != nil:
			return err
		case before.Status == "pending" || before.Status == "sending":
			return notificationdomain.ErrDeliveryActive
		case !before.Enabled:
			return notificationdomain.ErrWebhookDisabled
		}
		row, err := queries.RequeueWebhookDelivery(ctx, sqlcstore.RequeueWebhookDeliveryParams{ProjectID: projectID, WebhookID: webhookID, ID: deliveryID})
		if err != nil {
			return err
		}
		requeued = delivery(sqlcstore.ListWebhookDeliveriesRow(row))
		return recordWebhookChange(ctx, queries, projectID, actor, "webhook.redelivered", webhookID, map[string]any{
			"delivery_id": deliveryID, "event": before.EventType, "previous_status": before.Status,
		})
	})
	if err != nil {
		return notificationdomain.Delivery{}, fmt.Errorf("redeliver webhook: %w", err)
	}
	return requeued, nil
}

func (store *WebhookStore) inTransaction(ctx context.Context, work func(*sqlcstore.Queries) error) error {
	return pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		return work(store.queries.WithTx(transaction))
	})
}

func recordWebhookChange(ctx context.Context, queries *sqlcstore.Queries, projectID string, actor auth.Actor, action, webhookID string, detail map[string]any) error {
	return audit.Record(ctx, queries, audit.Entry{
		ProjectID: projectID, Actor: actor, Action: action, TargetType: "webhook", TargetID: webhookID, Detail: detail,
	})
}
