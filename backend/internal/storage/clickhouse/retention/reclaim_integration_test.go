package retention_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// The rows of a project with a short policy leave the disk while a project that shares the partition
// keeps its own, but only once enough of the partition is deleted.
func TestDeletedRowsLeaveSharedPartitionsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	const small, large, keeper = chtest.Project, "01900000-0000-7000-8000-000000000003", "01900000-0000-7000-8000-000000000004"
	at := time.Now().UTC().Add(-72 * time.Hour)
	for project, count := range map[string]int{small: 10, large: 30, keeper: 60} {
		var events []telemetry.Event
		for index := range count {
			event := chtest.Log(at.Add(time.Duration(index)*time.Millisecond), fmt.Sprint(project, index))
			event.ProjectID = project
			events = append(events, event)
		}
		if err := store.StoreLogs(ctx, project, chtest.Environment, events); err != nil {
			t.Fatal(err)
		}
	}
	// One part, as an old partition usually is, that no merge will touch again.
	if err := store.Exec(ctx, "OPTIMIZE TABLE tracepilot_log_records FINAL"); err != nil {
		t.Fatal(err)
	}
	reclaim := func(project string) (visible, onDisk int64) {
		t.Helper()
		if err := store.ExpireProjectTelemetry(ctx, project, time.Now().Add(-24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		store.WaitForMutations(t)
		if err := store.ReclaimDeletedRows(ctx); err != nil {
			t.Fatal(err)
		}
		store.WaitForMutations(t)
		return store.Count(t, "SELECT count() FROM tracepilot_log_records"),
			store.Count(t, "SELECT toInt64(sum(rows)) FROM system.parts WHERE database = currentDatabase() AND table = 'tracepilot_log_records' AND active")
	}
	if visible, onDisk := reclaim(small); visible != 90 || onDisk != 100 {
		t.Errorf("a tenth deleted: %d visible, %d on disk, want 90 and 100", visible, onDisk)
	}
	if visible, onDisk := reclaim(large); visible != 60 || onDisk != 60 {
		t.Errorf("two fifths deleted: %d visible, %d on disk, want 60 and 60", visible, onDisk)
	}
}
