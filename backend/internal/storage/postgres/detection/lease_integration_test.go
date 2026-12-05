package detection_test

import (
	"context"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestDetectionLeaseExcludesAnotherReplicaAndReleasesIntegration(t *testing.T) {
	database := pgtest.OpenDatabase(t)
	defer database.Close()
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := database.WithDetectionLease(context.Background(), func(context.Context) (int, error) { close(started); <-release; return 1, nil })
		done <- err
	}()
	<-started
	count, err := database.WithDetectionLease(context.Background(), func(context.Context) (int, error) { t.Error("second replica ran the same pass"); return 2, nil })
	close(release)
	if firstError := <-done; firstError != nil {
		t.Fatal(firstError)
	}
	if err != nil || count != 0 {
		t.Fatalf("busy lease: %d, %v", count, err)
	}
	count, err = database.WithDetectionLease(context.Background(), func(context.Context) (int, error) { return 3, nil })
	if err != nil || count != 3 {
		t.Fatalf("released lease: %d, %v", count, err)
	}
}
