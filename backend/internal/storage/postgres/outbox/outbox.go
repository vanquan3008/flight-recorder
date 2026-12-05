package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgbatch"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// Fixed epoch keeps deterministic IDs independent of wall clock while created_at tracks order.
func webhookDeliveryID(projectID, webhookID, eventType, eventKey string) string {
	return telemetry.DeterministicID(time.Unix(0, 0), "webhook-delivery", projectID, webhookID, eventType, eventKey)
}

// EnqueueDeliveries durably queues outbound deliveries inside the event's transaction; eventKey deduplicates retries.
func EnqueueDeliveries(ctx context.Context, transaction pgx.Tx, projectID, eventType, eventKey string, payload any) error {
	if eventKey == "" {
		return errors.New("webhook delivery requires an event key")
	}
	encoded, marshalError := json.Marshal(map[string]any{"event": eventType, "payload": payload})
	if marshalError != nil {
		return fmt.Errorf("marshal webhook payload: %w", marshalError)
	}
	queries := sqlcstore.New(transaction)
	webhookIDs, queryError := queries.ListSubscribedWebhookIDs(ctx, sqlcstore.ListSubscribedWebhookIDsParams{ProjectID: projectID, EventType: eventType})
	if queryError != nil {
		return fmt.Errorf("list subscribed webhooks: %w", queryError)
	}
	queue := &pgbatch.Queue{}
	writes := sqlcstore.New(queue)
	for _, webhookID := range webhookIDs {
		writes.EnqueueWebhookDelivery(ctx, sqlcstore.EnqueueWebhookDeliveryParams{
			ID:        webhookDeliveryID(projectID, webhookID, eventType, eventKey),
			ProjectID: projectID, WebhookID: webhookID, EventType: eventType, Payload: encoded,
		})
	}
	if insertError := queue.Send(ctx, transaction); insertError != nil {
		return fmt.Errorf("enqueue webhook deliveries: %w", insertError)
	}
	return nil
}

// RecordDeliveryOutcome persists a delivery result with explicit permanence and retry schedule.
// An outcome for a lease that expired and was claimed again carries an older attempt number and
// changes nothing; the worker holding the current lease records the result.
func (store *OutboxStore) RecordDeliveryOutcome(ctx context.Context, outcome notificationdomain.DeliveryOutcome) error {
	if execError := store.queries.RecordDeliveryAttempt(ctx, recordAttemptParams(outcome)); execError != nil {
		return fmt.Errorf("record delivery attempt: %w", execError)
	}
	return nil
}

func recordAttemptParams(outcome notificationdomain.DeliveryOutcome) sqlcstore.RecordDeliveryAttemptParams {
	nextAttempt := outcome.NextAttemptAt
	if nextAttempt.IsZero() {
		nextAttempt = time.Now().UTC()
	}
	return sqlcstore.RecordDeliveryAttemptParams{
		ProjectID:     outcome.ProjectID,
		ID:            outcome.DeliveryID,
		WebhookID:     outcome.WebhookID,
		Attempt:       int32(outcome.Attempt),
		Succeeded:     outcome.Succeeded,
		Permanent:     outcome.Permanent,
		HTTPStatus:    pgvalue.OrNil(int32(outcome.HTTPStatus)),
		LastError:     outcome.LastError,
		NextAttemptAt: nextAttempt,
	}
}

// ClaimDueDeliveries leases due work and decrypts its secrets in one transaction.
func (store *OutboxStore) ClaimDueDeliveries(ctx context.Context, limit int) ([]notificationdomain.DeliveryAttempt, error) {
	if limit < 1 {
		return nil, errors.New("delivery claim limit must be positive")
	}
	var claimed []notificationdomain.DeliveryAttempt
	claimError := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		queries := store.queries.WithTx(transaction)

		// 1. Fail leases that expired on their final attempt, so a crash never earns an extra try.
		if _, failError := queries.FailExhaustedDeliveryLeases(ctx); failError != nil {
			return fmt.Errorf("fail exhausted delivery leases: %w", failError)
		}

		// 2. Lease due deliveries. The claim counts the attempt it starts.
		rows, queryError := queries.ClaimDueDeliveries(ctx, int32(limit))
		if queryError != nil {
			return queryError
		}

		// 3. Decrypt each secret. A secret the configured key cannot open fails only its own
		//    delivery: rolling back the claim would lease the same rows first on every poll and
		//    stall deliveries for every project behind them.
		claimed = make([]notificationdomain.DeliveryAttempt, 0, len(rows))
		for _, row := range rows {
			attempt := claimedAttempt(row)
			secret, decryptError := notificationdomain.DecryptSecret(store.encryptionKey, row.Secret)
			if decryptError != nil {
				if failError := queries.RecordDeliveryAttempt(ctx, recordAttemptParams(undecryptableOutcome(attempt, decryptError))); failError != nil {
					return fmt.Errorf("fail undecryptable delivery: %w", failError)
				}
				continue
			}
			attempt.Secret = secret
			claimed = append(claimed, attempt)
		}
		return nil
	})
	if claimError != nil {
		return nil, fmt.Errorf("claim webhook deliveries: %w", claimError)
	}
	return claimed, nil
}

// claimedAttempt maps a claimed row; the caller fills in the decrypted secret.
func claimedAttempt(row sqlcstore.ClaimDueDeliveriesRow) notificationdomain.DeliveryAttempt {
	return notificationdomain.DeliveryAttempt{
		Delivery: notificationdomain.Delivery{
			ID: row.ID, WebhookID: row.WebhookID, EventType: row.EventType, Status: row.Status,
			Attempt: int(row.Attempt), MaxAttempts: int(row.MaxAttempts), HTTPStatus: pgvalue.IntPointer(row.HTTPStatus),
			LastError: row.LastError, NextAttemptAt: row.NextAttemptAt, CreatedAt: row.CreatedAt,
		},
		ProjectID: row.ProjectID, URL: row.URL, Payload: row.Payload,
	}
}

// undecryptableOutcome fails a claimed delivery whose secret cannot be read with the configured
// key. Retrying cannot help until an operator restores the key, so the failure is permanent; the
// error names the cause without any secret material.
func undecryptableOutcome(attempt notificationdomain.DeliveryAttempt, cause error) notificationdomain.DeliveryOutcome {
	return notificationdomain.DeliveryOutcome{
		DeliveryID: attempt.ID,
		WebhookID:  attempt.WebhookID,
		ProjectID:  attempt.ProjectID,
		Attempt:    attempt.Attempt,
		LastError:  "decrypt webhook secret: " + cause.Error(),
		Permanent:  true,
	}
}
