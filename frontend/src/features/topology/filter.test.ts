import { expect, it } from "vitest";
import type { TopologyEdge, TopologyNode } from "../../shared/types";
import { filterTopology } from "./filter";

const node = (id: string, errors = 0): TopologyNode => ({ id, type: "service", name: id, error_count: errors });
const edge = (source: string, target: string, errors = 0): TopologyEdge => ({ source_node_id: source, target_node_id: target, kind: "service", call_count: 5, error_count: errors, average_latency_nanos: 1, p95_latency_nanos: 1, trace_ids: [] });
const nodes = [node("Web"), node("orders"), node("orders-db"), node("billing", 2), node("idle")];
const edges = [edge("Web", "orders", 1), edge("orders", "orders-db"), edge("Web", "billing")];

function names(search: string, errorsOnly = false) {
  const result = filterTopology(nodes, edges, search, errorsOnly);
  return { matches: result.matches.map((item) => item.name), drawn: result.nodes.map((item) => item.name), calls: result.edges.map((item) => `${item.source_node_id}>${item.target_node_id}`) };
}

it("keeps everything without a filter", () => {
  expect(filterTopology(nodes, edges, "  ", false)).toEqual({ matches: nodes, nodes, edges });
});

it("matches part of a name in any case and draws its neighbours", () => {
  expect(names("WEB")).toEqual({ matches: ["Web"], drawn: ["Web", "orders", "billing"], calls: ["Web>orders", "Web>billing"] });
  expect(names("order").matches).toEqual(["orders", "orders-db"]);
  expect(names("missing")).toEqual({ matches: [], drawn: [], calls: [] });
});

it("keeps failing calls, both of their ends, and services that failed on their own", () => {
  expect(names("", true)).toEqual({ matches: ["Web", "orders", "billing"], drawn: ["Web", "orders", "billing"], calls: ["Web>orders"] });
  expect(names("billing", true)).toEqual({ matches: ["billing"], drawn: ["billing"], calls: [] });
});
