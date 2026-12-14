export interface Page<T> { data: T[]; next_cursor?: string }

export type PerformanceStats = {
  requests: number;
  errors: number;
  requests_per_second: number;
  error_rate: number;
  average_latency_nanos: number;
  p95_latency_nanos: number;
  p99_latency_nanos: number;
};
export type PerformanceBucket = PerformanceStats & { from: string; to: string };
export type PerformanceGroup = PerformanceStats & { service: string; endpoint?: string };
export type RequestPerformance = {
  from: string;
  to: string;
  service: string;
  endpoint: string;
  bucket_seconds: number;
  limit: number;
  summary: PerformanceStats;
  series: PerformanceBucket[];
  services: PerformanceGroup[];
  endpoints: PerformanceGroup[];
};

export type TraceSummary = {
  trace_id: string;
  started_at: string;
  ended_at: string;
  duration_nanos: number;
  root_service: string;
  /** Name of the trace's first root span: the request that started it. */
  root_operation: string;
  span_count: number;
  error_count: number;
};

export type Span = {
  event_id?: string;
  trace_id: string;
  span_id: string;
  parent_span_id?: string;
  trace_state?: string;
  name: string;
  /** OTLP span kind: 0 unspecified, 1 internal, 2 server, 3 client, 4 producer, 5 consumer. */
  kind?: number;
  started_at: string;
  ended_at: string;
  duration_nanos?: number;
  status_code: string;
  status_message?: string;
  flags?: number;
  service_name: string;
  service_version?: string;
  resource_schema_url?: string;
  scope_name?: string;
  scope_version?: string;
  scope_schema_url?: string;
  scope_attributes?: unknown;
  attributes: unknown;
  resource_attributes: unknown;
  events: unknown;
  links: unknown;
  dropped_attributes_count?: number;
  dropped_events_count?: number;
  dropped_links_count?: number;
};

/** One page of a trace; next_cursor is present while more spans follow. */
export type TraceDetail = { trace_id: string; spans: Span[]; next_cursor?: string };

export type LogRecord = {
  event_id: string;
  occurred_at: string;
  trace_id?: string;
  span_id?: string;
  severity_text?: string;
  severity_number?: number;
  body: unknown;
  service_name: string;
  resource_schema_url?: string;
  resource_attributes: unknown;
  scope_schema_url?: string;
  attributes?: unknown;
  dropped_attributes_count?: number;
};

export type Incident = {
  id: string;
  primary_service: string;
  trace_id?: string;
  title: string;
  error_message?: string;
  severity: string;
  status: string;
  first_seen_at: string;
  last_seen_at: string;
  occurrence_count: number;
};

export type Issue = {
  id: string;
  fingerprint: string;
  primary_service: string;
  title: string;
  error_type?: string;
  error_message?: string;
  status: string;
  first_seen_at: string;
  last_seen_at: string;
  occurrence_count: number;
  first_release?: string;
  last_release?: string;
  resolved_at?: string;
  regressed_at?: string;
};

/** The latest retained failure of an issue. */
export type IssueEvent = {
  event_id: string;
  occurred_at: string;
  service_name: string;
  trace_id?: string;
  operation?: string;
  error_type?: string;
  error_message?: string;
  http_status?: number;
  stacktrace?: string;
};

export type IncidentOccurrence = {
  id: string;
  occurred_at: string;
  service_name: string;
  trace_id?: string;
  event_type: string;
  operation?: string;
  error_type?: string;
  error_message?: string;
};

export type IncidentEvent = Omit<IncidentOccurrence, "id">;

export type StatusChange = {
  id: string;
  previous_status: string;
  status: string;
  actor_user_id?: string;
  changed_at: string;
};

export type IncidentEvidence = {
  series_id?: string;
  id: string;
  signal_type: string;
  entity_type: string;
  entity_id: string;
  metric_name: string;
  direction: string;
  observed_value: number;
  baseline_value: number;
  change_ratio: number;
  trace_ids: string[];
  summary: string;
};

export type IncidentAnalysis = {
  incident_id: string;
  conclusion: string;
  hypotheses: {
    rank: number;
    entity_id: string;
    statement: string;
    confidence: number;
    evidence_ids: string[];
  }[];
  evidence: IncidentEvidence[];
  causal_graph: {
    source_entity_id: string;
    target_entity_id: string;
    relationship: string;
    confidence: number;
    evidence_ids: string[];
  }[];
};

/** A node of a single trace carries only its error count. */
export type TopologyNode = {
  id: string; type: string; name: string;
  request_count?: number; error_count?: number; average_latency_nanos?: number; p95_latency_nanos?: number;
};
export type TopologyEdge = {
  source_node_id: string;
  target_node_id: string;
  kind: string;
  call_count: number;
  error_count: number;
  average_latency_nanos: number;
  p95_latency_nanos: number;
  trace_ids: string[];
};
export type Topology = { from: string; to: string; nodes: TopologyNode[]; edges: TopologyEdge[] };

export type TelemetryQuality = {
  from: string;
  to: string;
  spans: number;
  orphan_spans: number;
  logs: number;
  uncorrelated_logs: number;
  metric_points: number;
};

export type ServiceSummary = {
  name: string;
  trace_count: number;
  request_count: number;
  error_count: number;
  error_rate: number;
  average_latency_nanos: number;
};

export type ServiceDependency = {
  service_name: string;
  call_count: number;
};

export type ServiceDependenciesResponse = {
  service: string;
  dependencies: ServiceDependency[];
};

export type MetricExemplar = {
  occurred_at: string;
  value: number;
  trace_id?: string;
  span_id?: string;
  attributes?: Record<string, unknown>;
};

export type MetricPoint = {
  id: string;
  series_id: string;
  name: string;
  unit: string;
  type: string;
  service: string;
  occurred_at: string;
  value?: number;
  count?: number;
  sum?: number;
  attributes: Record<string, unknown>;
  exemplars: MetricExemplar[];
};

export type ReplayComparison = {
  reason?: string;
  content_type?: string;
  response_bytes?: number;
  body_truncated?: boolean;
};

export type ReplayExecution = {
  id: string;
  incident_id: string;
  target: string;
  status: string;
  started_at?: string;
  completed_at?: string;
  duration_ns?: number;
  http_status?: number;
  comparison?: ReplayComparison;
  created_by: string;
  created_at: string;
};

export type ReplayResult = {
  target: string;
  status: string;
  reason?: string;
  http_status?: number;
  duration: number;
  content_type?: string;
  response_bytes: number;
  body_truncated: boolean;
};

export type ReplayOutcome = { id: string; result: ReplayResult };

export type LiveIncidentEvent = {
  event_id: string;
  service_name: string;
  title: string;
  severity: string;
  error_type?: string;
  error_message?: string;
  occurred_at: string;
  trace_id?: string;
};
