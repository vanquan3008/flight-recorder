package analytics

import (
	"math"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/query"
)

// The quantiles of no requests are NaN, which must not turn into a garbage latency.
func TestQuantileNanosReadsNoRequestsAsZero(t *testing.T) {
	if got := quantileNanos(float32(math.NaN())); got != 0 {
		t.Errorf("NaN = %d", got)
	}
	if got := quantileNanos(1500); got != 1500 {
		t.Errorf("1500 = %d", got)
	}
}

func TestTopGroupsOrdersByRequestsThenNames(t *testing.T) {
	group := func(service, endpoint string, requests int64) query.PerformanceGroup {
		return query.PerformanceGroup{Service: service, Endpoint: endpoint, PerformanceStats: query.PerformanceStats{Requests: requests}}
	}
	got := topGroups([]query.PerformanceGroup{group("b", "/x", 1), group("a", "/y", 5), group("a", "/x", 1), group("a", "/z", 1)}, 3)
	if len(got) != 3 || got[0].Endpoint != "/y" || got[1].Endpoint != "/x" || got[1].Service != "a" || got[2].Endpoint != "/z" {
		t.Fatalf("groups = %+v", got)
	}
}
