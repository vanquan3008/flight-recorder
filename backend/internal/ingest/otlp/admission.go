package otlp

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/tap"
)

const overloadedMessage = "OTLP receiver is at its concurrent request limit"

// grpcAdmissionKey marks a context whose request already holds a slot.
type grpcAdmissionKey struct{}

// admit reserves a request slot without waiting, unless the gRPC transport already holds one, and
// counts the request against its project's share. A rejected request is retryable: nothing was
// acknowledged on its behalf.
func (receiver *Receiver) admit(ctx context.Context) (release func(), admitted bool) {
	if receiver.slots == nil {
		return func() {}, true
	}
	project := receiver.projectID
	if scope, scoped := scopeFrom(ctx); scoped {
		project = scope.ProjectID
	}
	releaseProject, allowed := receiver.projects.TryAcquire(project, 1)
	if !allowed {
		return nil, false
	}
	if ctx.Value(grpcAdmissionKey{}) != nil {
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

// admitGRPCTransport reserves a gRPC request's slot. The tap runs before protobuf decoding: a
// handler-only limit leaves decoded requests unbounded across connections, since
// MaxConcurrentStreams is per connection.
func (receiver *Receiver) admitGRPCTransport(ctx context.Context, _ *tap.Info) (context.Context, error) {
	if receiver == nil || receiver.slots == nil {
		return ctx, nil
	}
	select {
	case receiver.slots <- struct{}{}:
		context.AfterFunc(ctx, func() { <-receiver.slots })
		return context.WithValue(ctx, grpcAdmissionKey{}, true), nil
	default:
		return nil, status.Error(codes.Unavailable, overloadedMessage)
	}
}
