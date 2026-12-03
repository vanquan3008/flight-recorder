package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type blockingTokenSource struct {
	calls   atomic.Int64
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (source *blockingTokenSource) GetIngestToken(_ context.Context, id string) (IngestToken, error) {
	source.calls.Add(1)
	source.once.Do(func() { close(source.started) })
	<-source.release
	return IngestToken{ID: id, ProjectID: "proj-1"}, nil
}

func TestCachedTokenSourceSingleflightCoalescesConcurrentMisses(t *testing.T) {
	source := &blockingTokenSource{started: make(chan struct{}), release: make(chan struct{})}
	cache := NewCachedTokenSource(source, time.Minute, 16)

	const callers = 8
	var wg sync.WaitGroup
	wg.Add(callers)
	errs := make(chan error, callers)
	for range callers {
		go func() {
			defer wg.Done()
			tok, err := cache.GetIngestToken(context.Background(), "hot-tok")
			if err == nil && tok.ID != "hot-tok" {
				err = errors.New("unexpected token ID")
			}
			errs <- err
		}()
	}
	<-source.started
	close(source.release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls := source.calls.Load(); calls != 1 {
		t.Fatalf("expected singleflight to collapse misses to 1 call, got %d", calls)
	}
}

func TestCachedTokenSourceLRUEvictsOldestWithoutFlushingAll(t *testing.T) {
	mock := &mockTokenSource{
		tokens: map[string]IngestToken{
			"tok-1": {ID: "tok-1", ProjectID: "proj-1"},
			"tok-2": {ID: "tok-2", ProjectID: "proj-1"},
			"tok-3": {ID: "tok-3", ProjectID: "proj-1"},
		},
	}
	cache := NewCachedTokenSource(mock, time.Hour, 2)
	ctx := context.Background()

	_, _ = cache.GetIngestToken(ctx, "tok-1")
	_, _ = cache.GetIngestToken(ctx, "tok-2")
	_, _ = cache.GetIngestToken(ctx, "tok-3") // evicts tok-1, keeps tok-2

	_, _ = cache.GetIngestToken(ctx, "tok-2") // hit!
	if calls := mock.calls.Load(); calls != 3 {
		t.Fatalf("expected tok-2 to remain cached (3 source calls total), got %d", calls)
	}
	_, _ = cache.GetIngestToken(ctx, "tok-1") // evicted -> miss!
	if calls := mock.calls.Load(); calls != 4 {
		t.Fatalf("expected tok-1 eviction to require reload (4 source calls), got %d", calls)
	}
}
