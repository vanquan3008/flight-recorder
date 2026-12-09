package analytics_test

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

const (
	kindInternal = 1
	kindServer   = 2
	kindClient   = 3
	kindProducer = 4
	kindConsumer = 5
)

// topologyTrace builds the spans of one trace, a millisecond apart.
type topologyTrace struct {
	id    string
	at    time.Time
	spans []telemetry.Event
}

func newTopologyTrace(number int, at time.Time) *topologyTrace {
	return &topologyTrace{id: fmt.Sprintf("%032x", number), at: at}
}

// add appends a span and returns its ID.
func (trace *topologyTrace) add(service string, kind int32, parent string, attributes map[string]any, links ...telemetry.SpanLink) string {
	spanID := trace.id[20:] + fmt.Sprintf("%04x", len(trace.spans)+1)
	at := trace.at.Add(time.Duration(len(trace.spans)) * time.Millisecond)
	trace.spans = append(trace.spans, telemetry.Event{ID: telemetry.DeterministicID(at, "topology", trace.id, spanID), ProjectID: chtest.Project,
		EnvironmentID: chtest.Environment, ServiceName: service, Type: telemetry.EventCustom, Signal: telemetry.SignalTrace, Timestamp: at,
		Duration: 100 * time.Millisecond, Status: "UNSET", Operation: "work", SpanKind: kind, TraceID: trace.id, SpanID: spanID,
		ParentSpanID: parent, RecordAttributes: attributes, SpanLinks: links})
	return spanID
}

func queueAttributes(name string) map[string]any {
	return map[string]any{"messaging.system": "kafka", "messaging.destination.name": name}
}

// topologyOf stores the traces and reads the edges around them.
func topologyOf(t *testing.T, store *chtest.Fixture, filter analysis.Filter, traces ...*topologyTrace) analysis.Topology {
	t.Helper()
	for _, trace := range traces {
		chtest.StoreSpans(t, store, trace.spans...)
	}
	filter.EnvironmentID = chtest.Environment
	if filter.From.IsZero() {
		filter.From, filter.To = traces[0].at, traces[0].at.Add(time.Minute)
	}
	topology, err := store.ListTopology(context.Background(), chtest.Project, filter)
	if err != nil {
		t.Fatal(err)
	}
	return topology
}

func expectEdges(t *testing.T, topology analysis.Topology, want map[string]string) {
	t.Helper()
	if got := edgeKinds(topology); !maps.Equal(got, want) || len(topology.Edges) != len(want) {
		t.Errorf("%d edges = %v, want %v", len(topology.Edges), got, want)
	}
	nodes := map[string]bool{}
	for _, node := range topology.Nodes {
		nodes[node.ID] = true
	}
	for _, edge := range topology.Edges {
		if !nodes[edge.SourceNodeID] || !nodes[edge.TargetNodeID] {
			t.Errorf("edge %s>%s has no node", edge.SourceNodeID, edge.TargetNodeID)
		}
	}
}

func nodeOf(t *testing.T, topology analysis.Topology, id string) analysis.TopologyNode {
	t.Helper()
	for _, node := range topology.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("node %s is missing from %+v", id, topology.Nodes)
	return analysis.TopologyNode{}
}

func topologyTime() time.Time { return time.Now().UTC().Truncate(time.Second).Add(-time.Minute) }

func TestTopologyDrawsACallChainWithoutAnExternalNodeIntegration(t *testing.T) {
	store, trace := chtest.New(t), newTopologyTrace(1, topologyTime())
	entry := trace.add("web", kindServer, "", nil)
	call := trace.add("web", kindClient, entry, map[string]any{"server.address": "orders.internal"})
	handler := trace.add("orders", kindServer, call, map[string]any{"http.response.status_code": int64(503)})
	trace.add("orders", kindClient, handler, map[string]any{"db.system": "postgresql", "db.namespace": "orders"})

	topology := topologyOf(t, store, analysis.Filter{}, trace)
	expectEdges(t, topology, map[string]string{"service:web>service:orders": "service", "service:orders>database:orders": "database"})
	// A 5xx fails the request even though its span left the status unset, and only where it happened.
	orders := nodeOf(t, topology, "service:orders")
	if orders.RequestCount != 1 || orders.ErrorCount != 1 || orders.AverageLatencyNano != int64(100*time.Millisecond) || orders.P95LatencyNano != int64(100*time.Millisecond) {
		t.Errorf("failing service = %+v", orders)
	}
	if web := nodeOf(t, topology, "service:web"); web.RequestCount != 1 || web.ErrorCount != 0 {
		t.Errorf("its caller = %+v; the caller's own request succeeded", web)
	}
	if database := nodeOf(t, topology, "database:orders"); database.RequestCount != 1 || database.ErrorCount != 0 {
		t.Errorf("database = %+v", database)
	}

	// Incident evidence about the client span names the external system.
	everything := topologyOf(t, store, analysis.Filter{EveryEdge: true}, trace)
	if kinds := edgeKinds(everything); kinds["service:web>external:orders.internal"] != "external" {
		t.Errorf("every edge = %v, want the external call too", kinds)
	}
}

func TestTopologyAnswersACallThatOutlivesItsWindowIntegration(t *testing.T) {
	store, trace := chtest.New(t), newTopologyTrace(1, topologyTime())
	call := trace.add("web", kindClient, "", map[string]any{"server.address": "orders.internal"})
	trace.add("orders", kindServer, call, nil)
	filter := analysis.Filter{From: trace.at, To: trace.at.Add(time.Millisecond)}
	expectEdges(t, topologyOf(t, store, filter, trace), map[string]string{})
}

func TestTopologyKeepsCallsNoServiceAnswersIntegration(t *testing.T) {
	store, at := chtest.New(t), topologyTime()
	trace := newTopologyTrace(1, at)
	entry := trace.add("web", kindServer, "", nil)
	trace.add("web", kindClient, entry, map[string]any{"server.address": "api.stripe.com"})
	trace.add("web", kindInternal, trace.spans[1].SpanID, nil) // A span inside the caller answers nothing.
	// The handler of this call was never received, but the call names a service that reports spans.
	trace.add("web", kindClient, entry, map[string]any{"peer.service": "orders", "http.response.status_code": int64(503)})
	trace.add("pricing", kindInternal, entry, nil) // Reports no request of its own.
	// Before the window, so it reported nothing within it.
	earlier := newTopologyTrace(2, at.Add(-30*time.Minute))
	earlier.add("orders", kindServer, "", nil)
	// The parent of this span was never received.
	orphan := newTopologyTrace(3, at)
	orphan.add("billing", kindServer, "ffffffffffffffff", nil)

	topology := topologyOf(t, store, analysis.Filter{From: at, To: at.Add(time.Minute)}, trace, earlier, orphan)
	expectEdges(t, topology, map[string]string{"service:web>external:api.stripe.com": "external", "service:web>service:orders": "service", "service:web>service:pricing": "service"})
	if pricing := nodeOf(t, topology, "service:pricing"); pricing.RequestCount != 1 {
		t.Errorf("service without requests = %+v, want the call to it", pricing)
	}
	if orders := nodeOf(t, topology, "service:orders"); orders.RequestCount != 1 || orders.ErrorCount != 1 {
		t.Errorf("unreachable service = %+v, want the failed call to it", orders)
	}
	if billing := nodeOf(t, topology, "service:billing"); billing.RequestCount != 1 {
		t.Errorf("service with a missing parent = %+v", billing)
	}
}

func TestTopologyLeadsThroughQueuesToConsumersIntegration(t *testing.T) {
	store, at := chtest.New(t), topologyTime()
	traced := newTopologyTrace(1, at)
	entry := traced.add("web", kindServer, "", nil)
	sent := traced.add("web", kindProducer, entry, queueAttributes("emails"))
	traced.add("mailer", kindConsumer, sent, queueAttributes("emails"))
	// A consumer that starts its own trace and links to the message it received.
	batch := newTopologyTrace(2, at)
	batch.add("audit", kindConsumer, "", queueAttributes("emails"), telemetry.SpanLink{TraceID: traced.id, SpanID: sent})

	topology := topologyOf(t, store, analysis.Filter{}, traced, batch)
	expectEdges(t, topology, map[string]string{"service:web>queue:emails": "queue", "queue:emails>service:mailer": "queue", "queue:emails>service:audit": "queue"})
	if queue := nodeOf(t, topology, "queue:emails"); queue.RequestCount != 1 {
		t.Errorf("queue = %+v, want only the message sent to it", queue)
	}
	expectEdges(t, topologyOf(t, store, analysis.Filter{Service: "mailer"}, traced), map[string]string{"queue:emails>service:mailer": "queue"})
	if kinds := edgeKinds(topologyOf(t, store, analysis.Filter{EveryEdge: true}, traced)); kinds["service:web>service:mailer"] != "service" || kinds["service:web>service:audit"] != "async" {
		t.Errorf("every edge = %v, want the producer linked to its consumers", kinds)
	}
}

func TestTopologyConnectsConsumersTheQueueDoesNotIntegration(t *testing.T) {
	store, at := chtest.New(t), topologyTime()
	traced := newTopologyTrace(1, at)
	entry := traced.add("web", kindServer, "", nil) // Sends without a span of its own.
	traced.add("mailer", kindConsumer, entry, queueAttributes("emails"))
	renamed := newTopologyTrace(2, at) // An exchange routes to a queue of another name.
	published := renamed.add("shop", kindProducer, "", queueAttributes("order-exchange"))
	renamed.add("billing", kindConsumer, published, queueAttributes("billing-queue"))

	expectEdges(t, topologyOf(t, store, analysis.Filter{}, traced, renamed), map[string]string{
		"service:web>service:mailer": "service", "queue:emails>service:mailer": "queue",
		"service:shop>service:billing": "service", "service:shop>queue:order-exchange": "queue", "queue:billing-queue>service:billing": "queue",
	})
}

func TestTopologyFollowsSpanLinksIntegration(t *testing.T) {
	store, at := chtest.New(t), topologyTime()
	request := newTopologyTrace(1, at)
	scheduled := request.add("web", kindServer, "", nil)
	job := newTopologyTrace(2, at)
	link := telemetry.SpanLink{TraceID: request.id, SpanID: scheduled}
	missing := telemetry.SpanLink{TraceID: "ffffffffffffffffffffffffffffffff", SpanID: "ffffffffffffffff"}
	root := job.add("worker", kindInternal, "", nil, link, missing)
	// A link to the span's own parent says nothing new.
	job.add("storage", kindServer, root, nil, telemetry.SpanLink{TraceID: job.id, SpanID: root})

	expectEdges(t, topologyOf(t, store, analysis.Filter{}, request, job), map[string]string{
		"service:web>service:worker": "async", "service:worker>service:storage": "service",
	})
}
