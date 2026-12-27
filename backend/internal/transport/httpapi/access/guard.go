// Package access is the API's security boundary. It authenticates every request against the scope
// its route declares, selects the project and environment, and bounds how many requests use the
// database at once, before any handler runs.
package access

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/vanquan3008/tracepilot/internal/admission"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const (
	// signInSlots bounds concurrent sign-ins, which have their own pool.
	signInSlots = 16
	// exportSlots bounds concurrent exports in one process, so they never crowd out searches. One project
	// takes at most half of them, and one person one.
	exportSlots = 4
	// exportTimeout bounds a whole export.
	exportTimeout = 5 * time.Minute
	// gateWait is how long a request waits for a free slot before it is refused.
	// It absorbs a burst without letting a backlog grow.
	gateWait = 500 * time.Millisecond
)

// Store is what admission reads on every request.
type Store interface {
	GetUser(context.Context, string) (auth.User, error)
	GetProject(context.Context, string) (auth.Project, error)
	MemberRole(ctx context.Context, projectID, userID string) (string, error)
	ListEnvironments(context.Context, string) ([]auth.Environment, error)
}

// Config holds the admission settings. The configuration loader validates and defaults them.
type Config struct {
	TokenSecret          []byte
	PreviousTokenSecrets [][]byte
	TokenIssuer          string
	TokenAudience        string
	// The configured project keeps its configured environment without a lookup.
	DefaultProjectID     string
	DefaultEnvironmentID string

	IdentityCacheTTL   time.Duration
	IdentityCacheLimit int
	ScopeCacheTTL      time.Duration
	ScopeCacheLimit    int

	MaxConcurrentQueries         int
	MaxConcurrentLogQueries      int
	MaxConcurrentMetadataQueries int
	RequestTimeout               time.Duration
	// RequireMFA is auth.RequireMFAOff, RequireMFAAdmins or RequireMFAAll.
	RequireMFA string
}

// Guard admits API requests. It owns the short-lived project and environment caches and the
// bounded slot pools.
type Guard struct {
	store   Store
	metrics *metrics.Registry
	errors  api.Errors

	tokenSecrets         [][]byte
	tokenIssuer          string
	tokenAudience        string
	defaultProjectID     string
	defaultEnvironmentID string

	projects     *ttlCache[auth.Project]
	environments *ttlCache[[]auth.Environment]

	queries        gate
	metadata       gate
	streamAuth     gate
	logQueries     gate
	signIns        gate
	exports        gate
	exporting      sync.Map // user ID -> struct{}: who has an export running
	requestTimeout time.Duration
	requireMFA     string
}

// gate is a bounded pool of slots. Log reads and sign-ins have their own, so they never wait behind
// slow PostgreSQL queries.
type gate struct {
	name     string
	slots    chan struct{}
	projects *admission.Projects
}

func New(configuration Config, store Store, logger *slog.Logger, registry *metrics.Registry) *Guard {
	secrets := make([][]byte, 0, 1+len(configuration.PreviousTokenSecrets))
	if len(configuration.TokenSecret) > 0 {
		secrets = append(secrets, configuration.TokenSecret)
	}
	secrets = append(secrets, configuration.PreviousTokenSecrets...)
	return &Guard{
		store:   store,
		metrics: registry,
		errors:  api.Errors{Logger: logger},

		tokenSecrets:         secrets,
		tokenIssuer:          configuration.TokenIssuer,
		tokenAudience:        configuration.TokenAudience,
		defaultProjectID:     configuration.DefaultProjectID,
		defaultEnvironmentID: configuration.DefaultEnvironmentID,

		projects:     newTTLCache[auth.Project](configuration.IdentityCacheTTL, configuration.IdentityCacheLimit),
		environments: newTTLCache[[]auth.Environment](configuration.ScopeCacheTTL, configuration.ScopeCacheLimit),

		queries:        newGate("query", configuration.MaxConcurrentQueries),
		metadata:       newGate("metadata", max(1, configuration.MaxConcurrentMetadataQueries)),
		streamAuth:     newGate("stream_auth", 4),
		logQueries:     newGate("logs", configuration.MaxConcurrentLogQueries),
		signIns:        newGate("auth", signInSlots),
		exports:        newGate("export", exportSlots),
		requestTimeout: configuration.RequestTimeout,
		requireMFA:     configuration.RequireMFA,
	}
}

// oneExportEach lets a person run one export at a time, so nobody holds every slot for the five minutes
// an export may take. It also refuses what cannot carry an export safely: HEAD, which matches the route
// and would run every query for no body, and HTTP/1.0, where a download cut short looks complete.
func (guard *Guard) oneExportEach(handle api.Handler) api.Handler {
	return func(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
		if request.Method != http.MethodGet || !request.ProtoAtLeast(1, 1) {
			render.WriteAPIError(responseWriter, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "an export is a GET over HTTP/1.1 or later")
			return
		}
		if _, running := guard.exporting.LoadOrStore(principal.UserID, struct{}{}); running {
			responseWriter.Header().Set("Retry-After", "10")
			render.WriteAPIError(responseWriter, http.StatusTooManyRequests, "EXPORT_RUNNING", "an export of yours is still running; wait for it to finish")
			return
		}
		defer guard.exporting.Delete(principal.UserID)
		handle(responseWriter, request, principal)
	}
}

func newGate(name string, size int) gate {
	return gate{name: name, slots: make(chan struct{}, size), projects: admission.NewProjects(int64(size))}
}

// Admit wraps a route's handler in the admission its route declares.
func (guard *Guard) Admit(route api.Route) http.HandlerFunc {
	switch {
	case route.Public:
		return guard.public(route.Handler)
	case route.Streaming:
		return guard.streaming(route.Scope, route.Handler)
	case route.Export:
		return guard.scoped(route.Scope, guard.exports, exportTimeout, guard.oneExportEach(route.Handler))
	case route.LogQuery:
		return guard.scoped(route.Scope, guard.logQueries, guard.requestTimeout, route.Handler)
	case route.TelemetryQuery:
		return guard.scoped(route.Scope, guard.queries, guard.requestTimeout, route.Handler)
	default:
		return guard.scoped(route.Scope, guard.metadata, guard.requestTimeout, route.Handler)
	}
}

func (guard *Guard) scoped(scope string, pool gate, timeout time.Duration, handle api.Handler) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		// 1. Bound total request lifetime before database-backed authentication
		queryContext, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()
		request = request.WithContext(queryContext)

		// Reserve bounded capacity before any database-backed authentication.
		release, admitted := guard.admit(request.Context(), pool)
		if !admitted {
			writeOverloaded(responseWriter)
			return
		}
		defer release()

		// 2. Authenticate caller and resolve environment
		principal, _, ok := guard.authenticate(responseWriter, request, scope)
		if !ok || !guard.selectEnvironment(responseWriter, request, &principal) {
			return
		}

		// 3. Acquire per-project and pool concurrency slots
		projectContext, cancelProject := context.WithTimeout(request.Context(), gateWait)
		releaseProject, projectError := pool.projects.Acquire(projectContext, principal.ProjectID, 1)
		cancelProject()
		if projectError != nil {
			writeOverloaded(responseWriter)
			return
		}
		defer releaseProject()
		// 4. Execute route handler
		handle(responseWriter, request, principal)
	}
}

func (guard *Guard) streaming(scope string, handle api.Handler) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		// 1. Authenticate caller and enforce strict non-expired token for streams
		authCtx, stopAuth := context.WithTimeout(request.Context(), min(2*time.Second, guard.requestTimeout))
		authRequest := request.WithContext(authCtx)
		release, admitted := guard.admit(authCtx, guard.streamAuth)
		if !admitted {
			stopAuth()
			writeOverloaded(responseWriter)
			return
		}
		principal, claims, ok := guard.authenticate(responseWriter, authRequest, scope)
		if ok {
			ok = guard.selectEnvironment(responseWriter, authRequest, &principal)
		}
		release()
		stopAuth()
		if !ok {
			return
		}
		if !time.Now().Before(claims.ExpiresAt) {
			render.WriteAPIError(responseWriter, http.StatusUnauthorized, "TOKEN_EXPIRED", "authentication required")
			return
		}
		// 2. Run stream until access expires or client disconnects
		streamContext, cancel := guard.watchStream(request.Context(), principal, claims)
		defer cancel()
		handle(responseWriter, request.WithContext(streamContext), principal)
	}
}

func (guard *Guard) public(handle api.Handler) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		release, admitted := guard.admit(request.Context(), guard.signIns)
		if !admitted {
			writeOverloaded(responseWriter)
			return
		}
		defer release()
		queryContext, cancel := context.WithTimeout(request.Context(), guard.requestTimeout)
		defer cancel()
		handle(responseWriter, request.WithContext(queryContext), auth.Principal{})
	}
}

func (guard *Guard) admit(ctx context.Context, pool gate) (func(), bool) {
	start := time.Now()
	timer := time.NewTimer(gateWait)
	defer timer.Stop()
	select {
	case pool.slots <- struct{}{}:
		guard.metrics.ObserveGateWait(pool.name, time.Since(start))
		guard.metrics.IncGateActive(pool.name)
		return func() {
			<-pool.slots
			guard.metrics.DecGateActive(pool.name)
		}, true
	case <-timer.C:
		guard.metrics.ObserveGateWait(pool.name, time.Since(start))
		return nil, false
	case <-ctx.Done():
		guard.metrics.ObserveGateWait(pool.name, time.Since(start))
		return nil, false
	}
}

func writeOverloaded(responseWriter http.ResponseWriter) {
	responseWriter.Header().Set("Retry-After", "1")
	render.WriteAPIError(responseWriter, http.StatusServiceUnavailable, "OVERLOADED", "too many requests are running; retry shortly")
}

// ForgetProject drops a renamed project (and any cached slug/reference keys) from the cache.
func (guard *Guard) ForgetProject(projectID string) {
	guard.projects.forgetWhere(func(project auth.Project) bool {
		return project.ID == projectID
	})
}

// ForgetEnvironments drops a project's environment list after one is added.
func (guard *Guard) ForgetEnvironments(projectID string) { guard.environments.forget(projectID) }
