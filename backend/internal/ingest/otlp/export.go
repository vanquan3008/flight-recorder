package otlp

import (
	"context"
	"errors"
	"fmt"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

func (receiver *Receiver) exportTraces(ctx context.Context, request *collectortracepb.ExportTraceServiceRequest) (*collectortracepb.ExportTraceServiceResponse, error) {
	events, rejected := receiver.normalizerFor(ctx).Traces(request.GetResourceSpans())
	persisted, invalid, submitError := receiver.pipeline.Submit(ctx, events)
	if settleError := receiver.settle("traces", persisted, rejected, invalid, submitError); settleError != nil {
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
	persisted, invalid, submitError := receiver.pipeline.Submit(ctx, events)
	if settleError := receiver.settle("logs", persisted, 0, invalid, submitError); settleError != nil {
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
	if receiver.metricsPipeline == nil {
		// Metrics pipeline not configured — accept silently to avoid breaking
		// senders that include metrics alongside traces/logs.
		return &collectormetricspb.ExportMetricsServiceResponse{}, nil
	}
	points, rejected := receiver.normalizerFor(ctx).Metrics(request.GetResourceMetrics())
	persisted, invalid, submitError := receiver.metricsPipeline.SubmitMetrics(ctx, points)
	if settleError := receiver.settle("metrics", persisted, rejected, invalid, submitError); settleError != nil {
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

// settle records committed events, records rejected by validation before queueing, and records
// storage rejected as invalid after queueing. Partial success tells an OTLP client not to retry, and
// storage and admission failures are temporary, so a submit error fails the whole request and relies
// on stable IDs for the retry.
func (receiver *Receiver) settle(signal string, persisted, rejected, invalid int, submitError error) error {
	receiver.metrics.ObserveIngested(signal, persisted)
	if rejected > 0 {
		receiver.metrics.ObserveRejected(signal, "validation", rejected)
	}
	if invalid > 0 {
		receiver.metrics.ObserveRejected(signal, "invalid", invalid)
	}
	if submitError != nil {
		return errors.New(signal + " ingestion unavailable")
	}
	return nil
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
