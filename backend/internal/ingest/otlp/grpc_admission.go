package otlp

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/tap"
)

type grpcAdmissionKey struct{}

// The tap runs before protobuf decoding. A handler-only limit leaves decoded
// requests unbounded across connections, since MaxConcurrentStreams is per connection.
func (receiver *Receiver) admitGRPCTransport(ctx context.Context, _ *tap.Info) (context.Context, error) {
	if receiver == nil || receiver.slots == nil {
		return ctx, nil
	}
	select {
	case receiver.slots <- struct{}{}:
		context.AfterFunc(ctx, func() { <-receiver.slots })
		return context.WithValue(ctx, grpcAdmissionKey{}, true), nil
	default:
		return nil, status.Error(codes.Unavailable, "OTLP receiver is at its concurrent request limit")
	}
}
