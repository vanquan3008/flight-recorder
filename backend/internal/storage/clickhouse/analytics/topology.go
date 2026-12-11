package analytics

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// answerSkew is how far outside a window the span answering one of its calls may start.
const answerSkew = time.Minute

// topologyRow is an edge or, without a source, the total of the edges into a target.
type topologyRow struct {
	SourceType          string   `ch:"source_type"`
	SourceName          string   `ch:"source_name"`
	TargetType          string   `ch:"target_type"`
	TargetName          string   `ch:"target_name"`
	EdgeKind            string   `ch:"edge_kind"`
	CallCount           int64    `ch:"call_count"`
	ErrorCount          int64    `ch:"error_count"`
	AverageLatencyNanos int64    `ch:"average_latency_nanos"`
	P95LatencyNanos     int64    `ch:"p95_latency_nanos"`
	TraceIDs            []string `ch:"trace_ids"`
}

type topologyServiceRow struct {
	Name                string `ch:"name"`
	RequestCount        int64  `ch:"request_count"`
	ErrorCount          int64  `ch:"error_count"`
	AverageLatencyNanos int64  `ch:"average_latency_nanos"`
	P95LatencyNanos     int64  `ch:"p95_latency_nanos"`
}

// ListTopology returns how services call each other and their dependencies, with the requests each
// node handled. An edge leads to a service from the one whose span its own span continues or links to,
// to a dependency from its caller, and from a queue to its consumer.
//
// Unless the filter asks for every edge, a relationship is drawn once: a client span that another span
// answers, or that names a known service, is not an external call, and a consumer is reached through
// the queue alone.
func (store *Analytics) ListTopology(ctx context.Context, projectID string, filter analysis.Filter) (analysis.Topology, error) {
	where, parameters, err := client.Scope(projectID, filter.EnvironmentID)
	if err != nil {
		return analysis.Topology{}, err
	}
	filter.From = client.MaxTime(filter.From, filter.Since)
	between := func(fromName string, from time.Time, toName string, to time.Time) string {
		window := client.AddTime(append([]string{}, where...), parameters, "started_at", fromName, ">=", client.MaxTime(from, filter.Since))
		return strings.Join(client.AddTime(window, parameters, "started_at", toName, "<", to), " AND ")
	}
	window := between("from", filter.From, "to", filter.To)
	parents := between("parent_from", parentStart(filter.From), "to", filter.To)
	answers := between("answer_from", shift(filter.From, -answerSkew), "answer_to", shift(filter.To, answerSkew))
	parameters["service"] = filter.Service
	parameters["every_edge"] = strconv.FormatBool(filter.EveryEdge)
	// The order follows the placeholders in list_topology.sql: child spans, their causes, the known services
	// an external call may name, calls to dependencies, the server spans that answer them.
	statement := fmt.Sprintf(listTopologySQL, window, parents, parents, window, answers, client.FinalSettings)
	rows, err := client.QueryRows[topologyRow](ctx, store.client, statement, parameters)
	if err != nil {
		return analysis.Topology{}, err
	}
	services, err := client.QueryRows[topologyServiceRow](ctx, store.client, fmt.Sprintf(listTopologyServicesSQL, window, client.FinalSettings), parameters)
	if err != nil {
		return analysis.Topology{}, err
	}
	nodes, edges := topologyGraph(rows, services, filter.Service)
	return analysis.Topology{From: filter.From, To: filter.To, Nodes: nodes, Edges: edges}, nil
}

// topologyGraph builds the nodes and edges around a service, or all of them when it is empty. A node is
// measured by the requests it handled itself, or by the calls into it when it reported none.
func topologyGraph(rows []topologyRow, services []topologyServiceRow, service string) ([]analysis.TopologyNode, []analysis.TopologyEdge) {
	nodes := make(map[string]analysis.TopologyNode)
	add := func(kind, name string) string {
		id := analysis.EntityID(kind, name)
		if _, exists := nodes[id]; !exists {
			nodes[id] = analysis.TopologyNode{ID: id, Type: kind, Name: name}
		}
		return id
	}
	edges := make([]analysis.TopologyEdge, 0, len(rows))
	for _, row := range rows {
		target := add(row.TargetType, row.TargetName)
		if row.SourceType == "" { // the total of the calls into the target
			nodes[target] = measured(nodes[target], row.CallCount, row.ErrorCount, row.AverageLatencyNanos, row.P95LatencyNanos)
			continue
		}
		edges = append(edges, analysis.TopologyEdge{
			SourceNodeID: add(row.SourceType, row.SourceName), TargetNodeID: target,
			Kind: row.EdgeKind, CallCount: row.CallCount, ErrorCount: row.ErrorCount,
			AverageLatencyNano: row.AverageLatencyNanos, P95LatencyNano: row.P95LatencyNanos, TraceIDs: row.TraceIDs,
		})
	}
	for _, row := range services {
		id := analysis.EntityID("service", row.Name)
		if _, onGraph := nodes[id]; !onGraph && service != "" && row.Name != service {
			continue // filtered to one service: keep only it and its neighbours
		}
		add("service", row.Name) // a service need not have an edge to appear
		if row.RequestCount > 0 {
			nodes[id] = measured(nodes[id], row.RequestCount, row.ErrorCount, row.AverageLatencyNanos, row.P95LatencyNanos)
		}
	}
	byID := func(a, b analysis.TopologyNode) int { return strings.Compare(a.ID, b.ID) }
	return slices.SortedFunc(maps.Values(nodes), byID), edges
}

func measured(node analysis.TopologyNode, requests, errors, average, p95 int64) analysis.TopologyNode {
	node.RequestCount, node.ErrorCount = requests, errors
	node.AverageLatencyNano, node.P95LatencyNano = average, p95
	return node
}
