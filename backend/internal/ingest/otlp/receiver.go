package otlp

import (
	"context"
	"net/netip"

	"github.com/vanquan3008/tracepilot/internal/admission"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

// Submitter stores trace and log events.
type Submitter interface {
	Submit(context.Context, []telemetry.Event) (persisted, rejected int, err error)
}

// MetricsSubmitter stores metric data points.
type MetricsSubmitter interface {
	SubmitMetrics(context.Context, []telemetry.MetricDataPoint) (persisted, rejected int, err error)
}

// Receiver authenticates, admits and normalizes OTLP exports, whichever transport they arrive on.
type Receiver struct {
	normalizer      *normalize.Normalizer
	projectID       string
	scopes          ScopeResolver
	pipeline        Submitter
	metricsPipeline MetricsSubmitter
	metrics         *metrics.Registry
	authenticate    func(context.Context, string) (auth.Principal, error)
	guard           *authGuard
	trustedProxies  []netip.Prefix
	// Caps concurrent request payload decoding/waiting; nil means unlimited.
	slots    chan struct{}
	projects *admission.Projects
}

func NewReceiver(
	configuration config.IngestionConfig,
	ingestionPipeline Submitter,
	metricsPipeline MetricsSubmitter,
	metricRegistry *metrics.Registry,
	authenticate func(context.Context, string) (auth.Principal, error),
) *Receiver {
	receiver := &Receiver{
		normalizer:      normalize.New(configuration),
		projectID:       configuration.ProjectID,
		pipeline:        ingestionPipeline,
		metricsPipeline: metricsPipeline,
		metrics:         metricRegistry,
		authenticate:    authenticate,
		guard:           newAuthGuard(configuration.AuthFailureLimit, configuration.AuthFailureWindow),
	}
	if configuration.MaxConcurrentRequests > 0 {
		receiver.slots = make(chan struct{}, configuration.MaxConcurrentRequests)
		receiver.projects = admission.NewProjects(int64(configuration.MaxConcurrentRequests))
	}
	return receiver
}

// WithTrustedProxies names the reverse proxies whose X-Forwarded-For is
// believed, so failed-authentication budgets are kept per real client instead
// of per proxy. Without it the connection's own address is always used.
func (receiver *Receiver) WithTrustedProxies(proxies []netip.Prefix) *Receiver {
	receiver.trustedProxies = proxies
	return receiver
}

// clientAddress attributes a request to a client; see config.ClientAddress.
func (receiver *Receiver) clientAddress(remoteAddr string, forwarded []string) string {
	return config.ClientAddress(remoteAddr, forwarded, receiver.trustedProxies)
}
