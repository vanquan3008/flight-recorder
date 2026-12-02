package analytics_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestServiceAndTopologyReadsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	chtest.ReadFixture(t, store, at)
	services, err := store.ListServices(ctx, chtest.Project, chtest.Environment, at.Add(-time.Minute), at.Add(time.Minute))
	if err != nil || len(services) != 3 || services[1].Name != "orders" || services[1].RequestCount != 1 || services[1].ErrorCount != 1 {
		t.Fatalf("services = %+v, %v", services, err)
	}
	dependencies, err := store.ListServiceDependencies(ctx, chtest.Project, chtest.Environment, "api", time.Time{})
	if err != nil || len(dependencies) != 1 || dependencies[0].ServiceName != "orders" || dependencies[0].CallCount != 1 {
		t.Fatalf("dependencies = %+v, %v", dependencies, err)
	}
	topology, err := store.ListTopology(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute)})
	if err != nil || len(topology.Edges) != 2 {
		t.Fatalf("topology = %+v, %v", topology, err)
	}
	edges := map[string]analysis.TopologyEdge{}
	for _, edge := range topology.Edges {
		edges[edge.SourceNodeID+">"+edge.TargetNodeID] = edge
	}
	if edge := edges["service:api>service:orders"]; edge.CallCount != 1 || edge.Kind != "service" {
		t.Fatalf("service edge = %+v", edge)
	}
	if edge := edges["service:orders>database:orders"]; edge.CallCount != 1 || edge.ErrorCount != 1 || edge.Kind != "database" {
		t.Fatalf("database edge = %+v", edge)
	}
	spans, orphans, points, err := store.SignalQuality(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute)})
	if err != nil || spans != 4 || orphans != 1 || points != 0 {
		t.Fatalf("quality = spans %d orphans %d points %d, %v", spans, orphans, points, err)
	}
}

func TestAnalyticsParentLookbackRespectsRetentionIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	cutoff := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	expiredParent := chtest.FlowSpan("private-api", cutoff.Add(-time.Second), "0000000000000001", "")
	retainedParent := chtest.FlowSpan("api", cutoff, "0000000000000002", "")
	childOfExpired := chtest.FlowSpan("queue", cutoff.Add(time.Second), "0000000000000003", expiredParent.SpanID)
	childOfRetained := chtest.FlowSpan("worker", cutoff.Add(time.Second), "0000000000000004", retainedParent.SpanID)
	chtest.StoreSpans(t, store, expiredParent, retainedParent, childOfExpired, childOfRetained)

	filter := analysis.Filter{EnvironmentID: chtest.Environment, From: cutoff.Add(time.Second), To: cutoff.Add(time.Minute), Since: cutoff}
	topology, err := store.ListTopology(ctx, chtest.Project, filter)
	if err != nil || len(topology.Edges) != 1 || topology.Edges[0].SourceNodeID != "service:api" {
		t.Fatalf("topology should join only the retained parent before the window: %+v, %v", topology, err)
	}
	if spans, orphans, _, err := store.SignalQuality(ctx, chtest.Project, filter); err != nil || spans != 2 || orphans != 1 {
		t.Fatalf("span quality returned %d spans and %d orphans, want 2 and 1: %v", spans, orphans, err)
	}
	if deps, err := store.ListServiceDependencies(ctx, chtest.Project, chtest.Environment, expiredParent.ServiceName, cutoff); err != nil || len(deps) != 0 {
		t.Fatalf("dependencies used an expired parent: %+v, %v", deps, err)
	}
	if deps, err := store.ListServiceDependencies(ctx, chtest.Project, chtest.Environment, retainedParent.ServiceName, cutoff); err != nil || len(deps) != 1 || deps[0].ServiceName != "worker" {
		t.Fatalf("dependencies missed the retained parent: %+v, %v", deps, err)
	}
}

func edgeKinds(topology analysis.Topology) map[string]string {
	edges := map[string]string{}
	for _, edge := range topology.Edges {
		edges[edge.SourceNodeID+">"+edge.TargetNodeID] = edge.Kind
	}
	return edges
}

func TestTopologyParentsIsolatedServicesAndTargetsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	nearParent := chtest.FlowSpan("gateway", now.Add(-30*time.Minute), "1111111111111111", "")
	nearChild := chtest.FlowSpan("worker", now, "2222222222222222", nearParent.SpanID)
	farParent := chtest.FlowSpan("batch", now.Add(-3*time.Hour), "3333333333333333", "")
	farChild := chtest.FlowSpan("loader", now, "4444444444444444", farParent.SpanID)
	farParent.TraceID, farChild.TraceID = chtest.PagingTraceID, chtest.PagingTraceID
	lonely := chtest.FlowSpan("standalone", now, "5555555555555555", "")
	lonely.TraceID = "33333333333333333333333333333333"
	dependency := func(spanID string, kind int32, attributes map[string]any) telemetry.Event {
		span := chtest.FlowSpan("worker", now, spanID, "")
		span.TraceID, span.SpanKind, span.RecordAttributes = "44444444444444444444444444444444", kind, attributes
		return span
	}
	chtest.StoreSpans(t, store, nearParent, nearChild, farParent, farChild, lonely,
		dependency("1000000000000001", 3, map[string]any{"db.system": "postgresql", "db.namespace": "orders"}),
		dependency("1000000000000002", 4, map[string]any{"messaging.system": "kafka", "messaging.destination.name": "payments"}),
		dependency("1000000000000003", 3, map[string]any{"peer.service": "billing-api"}),
		dependency("1000000000000004", 2, map[string]any{"http.route": "/orders"}))
	topology, err := store.ListTopology(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: now, To: now.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"service:gateway>service:worker": "service", "service:worker>database:orders": "database",
		"service:worker>queue:payments": "queue", "service:worker>external:billing-api": "external"}
	if got := edgeKinds(topology); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("edges = %v, want %v (a parent 3 hours old and a SERVER span add no edge)", got, want)
	}
	found := false
	for _, node := range topology.Nodes {
		found = found || node.ID == "service:standalone"
	}
	if !found {
		t.Fatalf("isolated service missing from nodes: %+v", topology.Nodes)
	}
}
