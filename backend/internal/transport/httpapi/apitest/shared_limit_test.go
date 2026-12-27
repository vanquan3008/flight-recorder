package apitest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/cache"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi"
)

// Two whole API servers behind one address must refuse a client at the same total as one would.
func TestTwoReplicasKeepOneRateLimitIntegration(t *testing.T) {
	address := os.Getenv("TRACEPILOT_REDIS_TEST_ADDRESS")
	if address == "" {
		t.Skip("set TRACEPILOT_REDIS_TEST_ADDRESS to a disposable Redis")
	}
	const limit = 9
	replicas := make([]*httpapi.Server, 2)
	for index := range replicas {
		counter, err := cache.New(config.CacheConfig{Driver: config.CacheDriverRedis, Address: address}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = counter.Close() })
		configuration := testConfig()
		configuration.HTTP.RateLimitRequests, configuration.HTTP.RateLimitWindow = limit, time.Minute
		dependencies := testDependencies(newIdentityBackend(auth.RoleOwner))
		dependencies.RateCounter = counter.(cache.Counter)
		replicas[index] = httpapi.New(configuration, dependencies)
	}
	unique := time.Now().UnixNano()
	client := fmt.Sprintf("[2001:db8:%x:%x::1]:4000", unique>>16&0xffff, unique&0xffff)
	refused := 0
	for index := range 2 * limit {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/services", nil)
		request.RemoteAddr = client
		signIn(request, "owner")
		response := httptest.NewRecorder()
		replicas[index%2].ServeHTTP(response, request)
		if response.Code == http.StatusTooManyRequests {
			refused++
			if response.Header().Get("Retry-After") == "" {
				t.Fatal("a refused client was not told when to retry")
			}
		} else if index >= limit {
			t.Fatalf("request %d passed a shared limit of %d with status %d", index+1, limit, response.Code)
		}
	}
	if refused != limit {
		t.Fatalf("refused %d of %d requests, want %d", refused, 2*limit, limit)
	}
}
