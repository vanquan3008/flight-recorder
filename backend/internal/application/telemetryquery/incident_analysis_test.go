package telemetryquery

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
)

type evidenceProbe struct {
	incidentReader
	evidence []analysis.Evidence
}

func (probe evidenceProbe) IncidentEvidence(context.Context, string, string, string) (string, []analysis.Evidence, bool, error) {
	return "web", probe.evidence, true, nil
}

// topologyProbe leaves an answered call out of the map, as storage does, unless asked for every edge.
type topologyProbe struct{ analyticsReader }

func (topologyProbe) ListTopology(_ context.Context, _ string, filter analysis.Filter) (analysis.Topology, error) {
	if !filter.EveryEdge {
		return analysis.Topology{}, nil
	}
	return analysis.Topology{Edges: []analysis.TopologyEdge{{SourceNodeID: "service:web", TargetNodeID: "external:orders.internal"}}}, nil
}

func TestIncidentAnalysisRelatesEvidenceTheServiceMapLeavesOut(t *testing.T) {
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	evidence := func(id, entity string) analysis.Evidence {
		return analysis.Evidence{ID: id, EntityID: entity, MetricName: "latency", WindowStartedAt: at, WindowEndedAt: at.Add(time.Minute), TraceIDs: []string{"trace"}}
	}
	service := New(nil, nil, topologyProbe{}, nil, evidenceProbe{evidence: []analysis.Evidence{
		evidence("1", "service:web"), evidence("2", "external:orders.internal"),
	}}, &testCutoff{})
	result, err := service.GetIncidentAnalysis(context.Background(), "project", "environment", "incident")
	if err != nil || len(result.Graph) != 1 {
		t.Fatalf("graph = %+v, %v; want the slow call related to its caller", result.Graph, err)
	}
}
