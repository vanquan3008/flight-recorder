package otlp

import (
	"context"
	"errors"
	"fmt"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
)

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

func (receiver *Receiver) exportMetrics(ctx context.Context, request *collectormetricspb.ExportMetricsServiceRequest) (*collectormetricspb.ExportMetricsServiceResponse, error) {
	points, rejected := receiver.normalizerFor(ctx).Metrics(request.GetResourceMetrics())
	if receiver.metricsPipeline == nil {
		return receiver.refuseMetrics(len(points) + rejected), nil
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

// refuseMetrics rejects every data point of a receiver that has nowhere to store them. Partial success
// keeps senders that also export traces and logs from retrying.
func (receiver *Receiver) refuseMetrics(points int) *collectormetricspb.ExportMetricsServiceResponse {
	response := &collectormetricspb.ExportMetricsServiceResponse{}
	if points > 0 {
		receiver.metrics.ObserveRejected("metrics", "unconfigured", points)
		response.PartialSuccess = &collectormetricspb.ExportMetricsPartialSuccess{
			RejectedDataPoints: int64(points),
			ErrorMessage:       "metrics ingestion is not configured; data points were not stored",
		}
	}
	return response
}

// settle counts what became of a request, except for its committed records: the pipelines count those.
// Partial success tells an OTLP client not to retry, and storage and admission failures are temporary,
// so a submit error fails the whole request and relies on stable IDs for the retry. The records
// submitted then all count as retryable, even those storage found invalid, because all are resent.
func (receiver *Receiver) settle(ctx context.Context, signal string, submitted, rejected, invalid int, submitError error) error {
	receiver.metrics.ObserveRejected(signal, "validation", rejected)
	if submitError != nil {
		receiver.metrics.ObserveRetryable(signal, retryReason(ctx, submitError), submitted)
		return errors.New(signal + " ingestion unavailable")
	}
	receiver.metrics.ObserveRejected(signal, "invalid", invalid)
	return nil
}

// retryReason names why a request has to be resent.
func retryReason(ctx context.Context, submitError error) string {
	switch {
	case ctx.Err() != nil:
		return "cancelled"
	case errors.Is(submitError, pipeline.ErrOverloaded):
		return "overload"
	case errors.Is(submitError, pipeline.ErrUnavailable):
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

// hasPartialSuccess reports whether an export response tells the client some records were rejected.
func hasPartialSuccess(response proto.Message) bool {
	reflected := response.ProtoReflect()
	field := reflected.Descriptor().Fields().ByName("partial_success")
	return field != nil && reflected.Has(field)
}
