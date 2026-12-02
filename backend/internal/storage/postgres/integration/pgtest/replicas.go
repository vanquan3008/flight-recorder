package pgtest

import (
	"context"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
)

// OpenReplica opens another application instance's connection pool onto the
// same database, with the same webhook key, the way a second replica would.
func OpenReplica(t *testing.T) *Database {
	t.Helper()
	replica, err := OpenWithOptions(context.Background(), config.DatabaseConfig{
		URL: os.Getenv("TRACEPILOT_DATABASE_URL"), MaxConnections: 4, MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute,
	}, Options{WebhookEncryptionKey: hex.EncodeToString([]byte(strings.Repeat("w", 32)))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(replica.Close)
	return replica
}

// RunOnReplicas runs work on every replica at the same time and returns each result.
func RunOnReplicas(replicas []*Database, work func(index int, replica *Database) error) []error {
	results := make([]error, len(replicas))
	var wait sync.WaitGroup
	start := make(chan struct{})
	for index, replica := range replicas {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			results[index] = work(index, replica)
		}()
	}
	close(start)
	wait.Wait()
	return results
}
