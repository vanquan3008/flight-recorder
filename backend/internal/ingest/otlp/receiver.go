package otlp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/admission"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize"
	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

// Submitter stores trace and log events. It returns the committed count, the
// count storage rejected as invalid, and an error for retryable failures.
type Submitter interface {
	Submit(context.Context, []telemetry.Event) (persisted, rejected int, err error)
}

// MetricsSubmitter stores metric data points. It returns the committed count,
// the count storage rejected as invalid, and an error for retryable failures.
type MetricsSubmitter interface {
	SubmitMetrics(context.Context, []telemetry.MetricDataPoint) (persisted, rejected int, err error)
}

type Receiver struct {
	normalizer      *normalize.Normalizer
	projectID       string
	scopes          ScopeResolver
	pipeline        Submitter
	metricsPipeline MetricsSubmitter
	metrics         *metrics.Registry
	authenticate    func(context.Context, string) (auth.Principal, error)
	guard           *authGuard
	trustedProxies  []netip.Prefix
	// slots bounds requests that are decoding, normalizing, or waiting on the
	// pipeline. Without it every concurrent request holds its decoded payload
	// plus per-record metadata, so memory grows with client concurrency instead
	// of staying under the configured budget. nil means unlimited.
	slots    chan struct{}
	projects *admission.Projects
}

func NewReceiver(
	configuration config.IngestionConfig,
	ingestionPipeline Submitter,
	metricsPipeline MetricsSubmitter,
	metricRegistry *metrics.Registry,
	authenticate func(context.Context, string) (auth.Principal, error),
) *Receiver {
	var slots chan struct{}
	if configuration.MaxConcurrentRequests > 0 {
		slots = make(chan struct{}, configuration.MaxConcurrentRequests)
	}
	receiver := &Receiver{
		slots:           slots,
		normalizer:      normalize.New(configuration),
		projectID:       configuration.ProjectID,
		pipeline:        ingestionPipeline,
		metricsPipeline: metricsPipeline,
		metrics:         metricRegistry,
		authenticate:    authenticate,
		guard:           newAuthGuard(configuration.AuthFailureLimit, configuration.AuthFailureWindow),
	}
	if slots != nil {
		receiver.projects = admission.NewProjects(int64(cap(slots)))
	}
	return receiver
}

// WithTrustedProxies names the reverse proxies whose X-Forwarded-For is
// believed, so failed-authentication budgets are kept per real client instead
// of per proxy. Without it the connection's own address is always used.
func (receiver *Receiver) WithTrustedProxies(proxies []netip.Prefix) *Receiver {
	receiver.trustedProxies = proxies
	return receiver
}

// clientAddress attributes a request to a client; see config.ClientAddress.
func (receiver *Receiver) clientAddress(remoteAddr string, forwarded []string) string {
	return config.ClientAddress(remoteAddr, forwarded, receiver.trustedProxies)
}

// admit reserves a request slot without waiting. A rejected request is
// retryable: nothing was decoded or acknowledged on its behalf.
func (receiver *Receiver) admit(contexts ...context.Context) (release func(), admitted bool) {
	if receiver.slots == nil {
		return func() {}, true
	}
	project := receiver.projectID
	if len(contexts) > 0 {
		if scope, ok := contexts[0].Value(scopeContextKey{}).(config.IngestionConfig); ok {
			project = scope.ProjectID
		}
	}
	releaseProject, allowed := receiver.projects.TryAcquire(project, 1)
	if !allowed {
		return nil, false
	}
	if len(contexts) > 0 && contexts[0].Value(grpcAdmissionKey{}) != nil {
		return releaseProject, true
	}
	select {
	case receiver.slots <- struct{}{}:
		return func() { <-receiver.slots; releaseProject() }, true
	default:
		releaseProject()
		return nil, false
	}
}

func (receiver *Receiver) exportTraces(ctx context.Context, request *collectortracepb.ExportTraceServiceRequest) (*collectortracepb.ExportTraceServiceResponse, error) {
	events, rejected := receiver.normalizerFor(ctx).Traces(request.GetResourceSpans())
	_, invalid, submitError := receiver.pipeline.Submit(ctx, events)
	if settleError := receiver.settle(ctx, "traces", len(events), rejected, invalid, submitError); settleError != nil {
		return nil, settleError
	}
	response := &collectortracepb.ExportTraceServiceResponse{}
	if rejected+invalid > 0 {
		response.PartialSuccess = &collectortracepb.ExportTracePartialSuccess{
			RejectedSpans: int64(rejected + invalid),
			ErrorMessage:  rejectionMessage("spans", invalid),
		}
	}
	return response, nil
}

func (receiver *Receiver) exportLogs(ctx context.Context, request *collectorlogspb.ExportLogsServiceRequest) (*collectorlogspb.ExportLogsServiceResponse, error) {
	reasons := make(map[string]int)
	events, rejected := receiver.normalizerFor(ctx).Logs(request.GetResourceLogs(), func(reason string) {
		reasons[reason]++
		receiver.metrics.ObserveRejected("logs", reason, 1)
	})
	_, invalid, submitError := receiver.pipeline.Submit(ctx, events)
	if settleError := receiver.settle(ctx, "logs", len(events), 0, invalid, submitError); settleError != nil {
		return nil, settleError
	}
	response := &collectorlogspb.ExportLogsServiceResponse{}
	if rejected+invalid > 0 {
		response.PartialSuccess = &collectorlogspb.ExportLogsPartialSuccess{
			RejectedLogRecords: int64(rejected + invalid),
			ErrorMessage:       rejectionMessage("log records", invalid) + fmt.Sprintf("; body_limit=%d, record_limit=%d, validation=%d", reasons["body_limit"], reasons["record_limit"], reasons["validation"]),
		}
	}
	return response, nil
}

// settle records the request's permanent rejections: records refused by validation before queueing
// and records storage rejected as invalid. Partial success tells an OTLP client not to retry them.
// Storage, admission, and shutdown failures are temporary, so a submit error fails the whole request,
// counts its submitted records as retryable, and relies on stable IDs to make the resend idempotent.
// The pipelines count committed records themselves, including records that commit after the
// request failed or was cancelled.
func (receiver *Receiver) settle(ctx context.Context, signal string, submitted, rejected, invalid int, submitError error) error {
	if rejected > 0 {
		receiver.metrics.ObserveRejected(signal, "validation", rejected)
	}
	if invalid > 0 {
		receiver.metrics.ObserveRejected(signal, "invalid", invalid)
	}
	if submitError != nil {
		receiver.metrics.ObserveRetryable(signal, retryReason(ctx, submitError), submitted)
		return errors.New(signal + " ingestion unavailable")
	}
	return nil
}

// retryReason names why a request must be resent, from a fixed set of metric labels.
func retryReason(ctx context.Context, submitError error) string {
	switch {
	case ctx.Err() != nil:
		return "cancelled"
	case errors.Is(submitError, pipeline.ErrOverloaded):
		return "overload"
	case errors.Is(submitError, pipeline.ErrUnavailable), errors.Is(submitError, context.Canceled):
		return "unavailable"
	default:
		return "storage"
	}
}

func rejectionMessage(records string, invalid int) string {
	if invalid > 0 {
		return "one or more " + records + " were rejected as invalid and must not be retried"
	}
	return "one or more " + records + " were rejected by validated ingestion limits"
}

type traceService struct {
	collectortracepb.UnimplementedTraceServiceServer
	receiver *Receiver
}

func (service *traceService) Export(ctx context.Context, request *collectortracepb.ExportTraceServiceRequest) (*collectortracepb.ExportTraceServiceResponse, error) {
	return handleGRPC(ctx, service.receiver, "traces", func(ctx context.Context) (*collectortracepb.ExportTraceServiceResponse, error) {
		return service.receiver.exportTraces(ctx, request)
	})
}

type logsService struct {
	collectorlogspb.UnimplementedLogsServiceServer
	receiver *Receiver
}

func (service *logsService) Export(ctx context.Context, request *collectorlogspb.ExportLogsServiceRequest) (*collectorlogspb.ExportLogsServiceResponse, error) {
	return handleGRPC(ctx, service.receiver, "logs", func(ctx context.Context) (*collectorlogspb.ExportLogsServiceResponse, error) {
		return service.receiver.exportLogs(ctx, request)
	})
}

func (receiver *Receiver) exportMetrics(ctx context.Context, request *collectormetricspb.ExportMetricsServiceRequest) (*collectormetricspb.ExportMetricsServiceResponse, error) {
	points, rejected := receiver.normalizerFor(ctx).Metrics(request.GetResourceMetrics())
	if receiver.metricsPipeline == nil {
		// Without a metrics pipeline nothing is stored, so the points are rejected instead of
		// acknowledged. Partial success keeps senders that also export traces and logs from retrying.
		receiver.metrics.ObserveRejected("metrics", "unconfigured", len(points)+rejected)
		return &collectormetricspb.ExportMetricsServiceResponse{PartialSuccess: &collectormetricspb.ExportMetricsPartialSuccess{
			RejectedDataPoints: int64(len(points) + rejected),
			ErrorMessage:       "metrics ingestion is not configured; data points were not stored",
		}}, nil
	}
	_, invalid, submitError := receiver.metricsPipeline.SubmitMetrics(ctx, points)
	if settleError := receiver.settle(ctx, "metrics", len(points), rejected, invalid, submitError); settleError != nil {
		return nil, settleError
	}
	response := &collectormetricspb.ExportMetricsServiceResponse{}
	if rejected+invalid > 0 {
		response.PartialSuccess = &collectormetricspb.ExportMetricsPartialSuccess{
			RejectedDataPoints: int64(rejected + invalid),
			ErrorMessage:       rejectionMessage("data points", invalid),
		}
	}
	return response, nil
}

type metricsService struct {
	collectormetricspb.UnimplementedMetricsServiceServer
	receiver *Receiver
}

func (service *metricsService) Export(ctx context.Context, request *collectormetricspb.ExportMetricsServiceRequest) (*collectormetricspb.ExportMetricsServiceResponse, error) {
	return handleGRPC(ctx, service.receiver, "metrics", func(ctx context.Context) (*collectormetricspb.ExportMetricsServiceResponse, error) {
		return service.receiver.exportMetrics(ctx, request)
	})
}
