package schema

import (
	"testing"

	"github.com/vanquan3008/tracepilot/internal/config"
)

func TestLogPartitionMustMatchTheTable(t *testing.T) {
	weekly := config.LogPartitionWeekly.PartitionExpr()
	for _, configured := range []config.LogPartition{"", config.LogPartitionWeekly} {
		if err := matchLogPartition(weekly, configured); err != nil {
			t.Errorf("weekly table refused with setting %q: %v", configured, err)
		}
	}
	for _, configured := range []config.LogPartition{config.LogPartitionDaily, config.LogPartitionMonthly, config.LogPartitionYearly} {
		if err := matchLogPartition(weekly, configured); err == nil {
			t.Errorf("weekly table accepted with setting %q", configured)
		}
	}
	if err := matchLogPartition("service_name", config.LogPartitionWeekly); err == nil {
		t.Error("unknown partition key accepted")
	}
}
