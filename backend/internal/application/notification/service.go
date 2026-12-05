// Package notification delivers durable, signed webhook notifications.
package notification

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

type Store interface {
	RecordDeliveryOutcome(context.Context, notificationdomain.DeliveryOutcome) error
	ClaimDueDeliveries(context.Context, int) ([]notificationdomain.DeliveryAttempt, error)
}

// Observer receives bounded-cardinality delivery outcomes without coupling
// the notification package to a concrete metrics implementation.
type Observer interface {
	ObserveWebhookAttempt(string)
}

type Config struct {
	PollInterval time.Duration
	Workers      int
	Timeout      time.Duration
	MaxResponse  int64
	Observer     Observer
}

type Service struct {
	store    Store
	client   *http.Client
	logger   *slog.Logger
	config   Config
	observer Observer
}

func NewService(store Store, logger *slog.Logger, configurations ...Config) *Service {
	configuration := Config{PollInterval: 5 * time.Second, Workers: 4, Timeout: 10 * time.Second, MaxResponse: 64 << 10}
	if len(configurations) > 0 {
		configuration.Observer = configurations[0].Observer
		if configurations[0].PollInterval > 0 {
			configuration.PollInterval = configurations[0].PollInterval
		}
		if configurations[0].Workers > 0 {
			configuration.Workers = configurations[0].Workers
		}
		if configurations[0].Timeout > 0 {
			configuration.Timeout = configurations[0].Timeout
		}
		if configurations[0].MaxResponse > 0 {
			configuration.MaxResponse = configurations[0].MaxResponse
		}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: store, logger: logger, config: configuration, observer: configuration.Observer, client: safeClient(configuration.Timeout)}
}

func (service *Service) Run(ctx context.Context) error {
	service.processDue(ctx)
	ticker := time.NewTicker(service.config.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			service.processDue(ctx)
		}
	}
}

// SendTest dispatches an immediate signed webhook.test probe without creating an outbox row.
func (service *Service) SendTest(ctx context.Context, hook notificationdomain.WebhookRecord) notificationdomain.WebhookTestResult {
	now := time.Now().UTC()
	deliveryID := telemetry.DeterministicID(now, "webhook-test", hook.ProjectID, hook.ID)
	payload, _ := json.Marshal(map[string]any{
		"event": "webhook.test",
		"payload": map[string]any{
			"webhook_id": hook.ID,
			"project_id": hook.ProjectID,
			"sent_at":    now.Format(time.RFC3339),
		},
	})
	started := time.Now()
	status, _, err := service.sendHTTP(ctx, deliveryID, hook, payload, now)
	elapsedMS := time.Since(started).Milliseconds()
	result := notificationdomain.WebhookTestResult{
		WebhookID:  hook.ID,
		DeliveryID: deliveryID,
		DurationMS: elapsedMS,
	}
	if status > 0 {
		code := status
		result.HTTPStatus = &code
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Succeeded = true
	return result
}

func (service *Service) processDue(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	batch, claimError := service.store.ClaimDueDeliveries(ctx, service.config.Workers)
	if claimError != nil {
		service.observe("claim_error")
		service.logger.ErrorContext(ctx, "claim webhook deliveries failed", "error", claimError)
		return
	}
	// Finish this bounded batch before another poll can lease more work.
	var requests sync.WaitGroup
	defer requests.Wait()
	for _, attempt := range batch {
		if ctx.Err() != nil {
			return
		}
		requests.Add(1)
		go func(attempt notificationdomain.DeliveryAttempt) {
			defer requests.Done()
			service.dispatchAttempt(ctx, attempt)
		}(attempt)
	}
}

func (service *Service) dispatchAttempt(ctx context.Context, attempt notificationdomain.DeliveryAttempt) {
	hook := notificationdomain.WebhookRecord{ID: attempt.WebhookID, ProjectID: attempt.ProjectID, URL: attempt.URL, Secret: attempt.Secret}
	service.dispatchWithAttempt(ctx, attempt.ID, attempt.Attempt, hook, attempt.Payload, attempt.ProjectID)
}

func (service *Service) dispatch(ctx context.Context, deliveryID string, hook notificationdomain.WebhookRecord, payload []byte, projectID string) {
	service.dispatchWithAttempt(ctx, deliveryID, 0, hook, payload, projectID)
}

// dispatchWithAttempt sends one claimed delivery. attempt is the number the claim
// gave it, counting this try; the store uses it to ignore the outcome if the lease
// expired and another worker took the delivery over.
func (service *Service) dispatchWithAttempt(ctx context.Context, deliveryID string, attempt int, hook notificationdomain.WebhookRecord, payload []byte, projectID string) {
	now := time.Now().UTC()
	status, retryAfter, err := service.sendHTTP(ctx, deliveryID, hook, payload, now)
	if err == nil {
		service.observe("success")
		outcome := notificationdomain.DeliveryOutcome{
			DeliveryID: deliveryID, WebhookID: hook.ID, ProjectID: projectID, Attempt: attempt,
			HTTPStatus: status, Succeeded: true, NextAttemptAt: now,
		}
		if recordError := service.recordOutcome(ctx, outcome); recordError != nil {
			service.logger.ErrorContext(ctx, "record webhook success failed", "delivery_id", deliveryID, "error", recordError)
		}
		return
	}

	service.observe("failure")
	permanent := isPermanentFailure(status, err)
	nextAt := now
	if !permanent {
		// The backoff grows with the failures before this one, so the first retry waits the base delay.
		nextAt = now.Add(retryDelay(attempt-1, retryAfter, now))
	}
	outcome := notificationdomain.DeliveryOutcome{
		DeliveryID: deliveryID, WebhookID: hook.ID, ProjectID: projectID, Attempt: attempt,
		HTTPStatus: status, LastError: err.Error(), Succeeded: false, Permanent: permanent, NextAttemptAt: nextAt,
	}
	if recordError := service.recordOutcome(ctx, outcome); recordError != nil {
		service.logger.ErrorContext(ctx, "record webhook failure failed", "delivery_id", deliveryID, "error", recordError)
	}
	service.logger.WarnContext(ctx, "webhook delivery failed", "webhook_id", hook.ID, "status", status, "permanent", permanent, "error", err)
}

func (service *Service) sendHTTP(ctx context.Context, deliveryID string, hook notificationdomain.WebhookRecord, payload []byte, now time.Time) (int, string, error) {
	signature := sign(payload, hook.Secret)
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPost, hook.URL, bytes.NewReader(payload))
	if requestError != nil {
		return 0, "", requestError
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "TracePilot-Webhook/1")
	request.Header.Set("X-TracePilot-Signature", "sha256="+signature)
	request.Header.Set("X-TracePilot-Delivery", deliveryID)
	request.Header.Set("X-TracePilot-Timestamp", strconv.FormatInt(now.Unix(), 10))
	response, doError := service.client.Do(request)
	if doError != nil {
		return 0, "", doError
	}
	defer response.Body.Close()
	_, _ = io.CopyN(io.Discard, response.Body, service.config.MaxResponse+1)
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return response.StatusCode, "", nil
	}
	return response.StatusCode, response.Header.Get("Retry-After"), fmt.Errorf("webhook returned HTTP %d", response.StatusCode)
}

// recordTimeout bounds writing a delivery outcome after shutdown has begun.
const recordTimeout = 5 * time.Second

// recordOutcome stores the outcome of one delivery on a context detached from
// cancellation so finished HTTP calls are not replayed after shutdown begins.
func (service *Service) recordOutcome(ctx context.Context, outcome notificationdomain.DeliveryOutcome) error {
	recordContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	return service.store.RecordDeliveryOutcome(recordContext, outcome)
}

func (service *Service) observe(outcome string) {
	if service.observer != nil {
		service.observer.ObserveWebhookAttempt(outcome)
	}
}

func sign(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}
