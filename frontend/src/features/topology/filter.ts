import type { TopologyEdge, TopologyNode } from "../../shared/types";

type FilteredTopology = {
  /** Nodes that match, for the list. */
  matches: TopologyNode[];
  /** Matches with their direct neighbours, and the calls between them, for the graph. */
  nodes: TopologyNode[];
  edges: TopologyEdge[];
};

export function filterTopology(nodes: TopologyNode[], edges: TopologyEdge[], search: string, errorsOnly: boolean): FilteredTopology {
  const term = search.trim().toLowerCase();
  const calls = errorsOnly ? edges.filter((edge) => edge.error_count > 0) : edges;
  const ends = (list: TopologyEdge[]) => list.flatMap((edge) => [edge.source_node_id, edge.target_node_id]);
  const failing = new Set(ends(calls));
  const matches = nodes.filter((node) => node.name.toLowerCase().includes(term) && (!errorsOnly || (node.error_count ?? 0) > 0 || failing.has(node.id)));
  const matched = new Set(matches.map((node) => node.id));
  const shown = calls.filter((edge) => matched.has(edge.source_node_id) || matched.has(edge.target_node_id));
  const drawn = new Set([...matched, ...ends(shown)]);
  return { matches, nodes: nodes.filter((node) => drawn.has(node.id)), edges: shown };
}
