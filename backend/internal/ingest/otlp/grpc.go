package otlp

import (
	"context"
	"crypto/tls"
	"errors"
	"strings"
	"time"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	_ "google.golang.org/grpc/encoding/gzip" // OTLP exporters, the Collector by default, send gzip.
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

const (
	grpcConnectionTimeout     = 10 * time.Second
	grpcKeepaliveMinTime      = 10 * time.Second
	grpcKeepaliveTime         = 2 * time.Minute
	grpcKeepaliveTimeout      = 20 * time.Second
	grpcMaxConnectionIdle     = 5 * time.Minute
	grpcMaxConnectionAge      = 30 * time.Minute
	grpcMaxConnectionAgeGrace = time.Minute
)

func newGRPCServer(receiver *Receiver, maxRecvMsgSize, maxConcurrentStreams int, tlsConfig *tls.Config) *grpc.Server {
	options := []grpc.ServerOption{
		grpc.InTapHandle(receiver.admitGRPCTransport),
		grpc.MaxRecvMsgSize(maxRecvMsgSize),
		grpc.MaxConcurrentStreams(uint32(max(maxConcurrentStreams, 1))),
		grpc.ConnectionTimeout(grpcConnectionTimeout),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             grpcKeepaliveMinTime,
			PermitWithoutStream: true,
		}),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionIdle:     grpcMaxConnectionIdle,
			MaxConnectionAge:      grpcMaxConnectionAge,
			MaxConnectionAgeGrace: grpcMaxConnectionAgeGrace,
			Time:                  grpcKeepaliveTime,
			Timeout:               grpcKeepaliveTimeout,
		}),
	}
	if tlsConfig != nil {
		options = append(options, grpc.Creds(credentials.NewTLS(tlsConfig)))
	}
	grpcServer := grpc.NewServer(options...)
	collectortracepb.RegisterTraceServiceServer(grpcServer, &traceService{receiver: receiver})
	collectorlogspb.RegisterLogsServiceServer(grpcServer, &logsService{receiver: receiver})
	collectormetricspb.RegisterMetricsServiceServer(grpcServer, &metricsService{receiver: receiver})
	return grpcServer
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

type metricsService struct {
	collectormetricspb.UnimplementedMetricsServiceServer
	receiver *Receiver
}

func (service *metricsService) Export(ctx context.Context, request *collectormetricspb.ExportMetricsServiceRequest) (*collectormetricspb.ExportMetricsServiceResponse, error) {
	return handleGRPC(ctx, service.receiver, "metrics", func(ctx context.Context) (*collectormetricspb.ExportMetricsServiceResponse, error) {
		return service.receiver.exportMetrics(ctx, request)
	})
}

// handleGRPC serves one OTLP/gRPC signal the same way: authenticate, take a slot, export, and
// record the outcome.
func handleGRPC[Response proto.Message](ctx context.Context, receiver *Receiver, signal string, export func(context.Context) (Response, error)) (response Response, returnError error) {
	startedAt := time.Now()
	defer func() {
		outcome := "ok"
		if returnError != nil {
			outcome = status.Code(returnError).String()
		} else if hasPartialSuccess(response) {
			outcome = "partial"
		}
		receiver.metrics.ObserveOTLPRequest("grpc", signal, outcome, time.Since(startedAt))
	}()
	ctx, authError := receiver.authorizeGRPC(ctx)
	if authError != nil {
		return response, authError
	}
	release, admitError := receiver.admitGRPC(ctx)
	if admitError != nil {
		return response, admitError
	}
	defer release()
	response, exportError := export(ctx)
	if exportError != nil {
		var none Response
		return none, status.Error(codes.Unavailable, exportError.Error())
	}
	return response, nil
}

func (receiver *Receiver) authorizeGRPC(ctx context.Context) (context.Context, error) {
	scoped, err := receiver.authorizeScope(ctx, grpcToken(ctx), grpcEnvironment(ctx), receiver.grpcClient(ctx))
	var throttled *throttledError
	switch {
	case err == nil:
		return scoped, nil
	case errors.As(err, &throttled):
		return ctx, throttledStatus(throttled.retryAfter)
	case errors.Is(err, auth.ErrUnauthorized):
		return ctx, status.Error(codes.Unauthenticated, "OTLP authentication failed")
	case errors.Is(err, ErrUnknownEnvironment):
		return ctx, status.Error(codes.InvalidArgument, "unknown environment for this project")
	default:
		return ctx, status.Error(codes.Unavailable, "OTLP authentication temporarily unavailable")
	}
}

// throttledStatus names the delay: an OTLP client treats RESOURCE_EXHAUSTED without one as permanent
// and drops the data it was sending.
func throttledStatus(retryAfter time.Duration) error {
	throttled := status.New(codes.ResourceExhausted, ErrThrottled.Error())
	detailed, detailError := throttled.WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(retryAfter)})
	if detailError != nil {
		return throttled.Err()
	}
	return detailed.Err()
}

func grpcEnvironment(ctx context.Context) string {
	if incoming, found := metadata.FromIncomingContext(ctx); found {
		if values := incoming.Get("x-environment"); len(values) > 0 {
			return strings.TrimSpace(values[0])
		}
	}
	return ""
}

func (receiver *Receiver) grpcClient(ctx context.Context) string {
	remote := ""
	if caller, found := peer.FromContext(ctx); found && caller.Addr != nil {
		remote = caller.Addr.String()
	}
	var forwarded []string
	if incoming, found := metadata.FromIncomingContext(ctx); found {
		forwarded = incoming.Get("x-forwarded-for")
	}
	return receiver.clientAddress(remote, forwarded)
}

func (receiver *Receiver) admitGRPC(ctx context.Context) (func(), error) {
	release, admitted := receiver.admit(ctx)
	if !admitted {
		return nil, status.Error(codes.Unavailable, overloadedMessage)
	}
	return release, nil
}

func grpcToken(ctx context.Context) string {
	metadataValues, exists := metadata.FromIncomingContext(ctx)
	if !exists {
		return ""
	}
	if values := metadataValues.Get("authorization"); len(values) > 0 {
		return bearerToken(values[0])
	}
	return ""
}
