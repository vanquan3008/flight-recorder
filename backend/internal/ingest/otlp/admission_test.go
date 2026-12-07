package otlp

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/vanquan3008/tracepilot/internal/admission"
)

func TestGRPCReservesBeforeDecodingAndDoesNotReserveTwice(t *testing.T) {
	receiver := &Receiver{slots: make(chan struct{}, 1), projects: admission.NewProjects(1)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reserved, err := receiver.admitGRPCTransport(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := receiver.admitGRPCTransport(context.Background(), nil); status.Code(err) != codes.Unavailable {
		t.Fatalf("second decode admitted: %v", err)
	}
	release, allowed := receiver.admit(reserved)
	if !allowed {
		t.Fatal("handler reserved its transport slot a second time")
	}
	release()
	if len(receiver.slots) != 1 {
		t.Fatal("handler released its slot before the RPC finished")
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for len(receiver.slots) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(receiver.slots) != 0 {
		t.Fatal("finished RPC leaked its decode slot")
	}
}
