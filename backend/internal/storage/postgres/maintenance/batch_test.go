package maintenance

import (
	"context"
	"math"
	"strconv"
	"testing"
	"time"
)

func TestRetentionRejectsInvalidBatchBeforeOpeningDatabase(t *testing.T) {
	store := &MaintenanceStore{}
	ctx, now := context.Background(), time.Now()
	operations := map[string]func(int) (int64, error){
		"incidents":  func(size int) (int64, error) { return store.DeleteIncidentsBefore(ctx, now, size) },
		"audit":      func(size int) (int64, error) { return store.DeleteAuditBefore(ctx, now, size) },
		"deliveries": func(size int) (int64, error) { return store.DeleteDeliveriesBefore(ctx, now, size) },
	}
	invalid := []int{-1, 0}
	if strconv.IntSize == 64 {
		overflow := int64(math.MaxInt32) + 1
		invalid = append(invalid, int(overflow))
	}
	for name, operation := range operations {
		t.Run(name, func(t *testing.T) {
			for _, size := range invalid {
				if count, err := operation(size); count != 0 || err == nil {
					t.Fatalf("size=%d count=%d err=%v, want rejection before database access", size, count, err)
				}
			}
		})
	}
}
