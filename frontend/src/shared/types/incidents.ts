export type Person = { id: string; display_name: string };

export type IncidentActivity = {
  id: string;
  kind: "note" | "assigned";
  actor?: Person;
  assignee?: Person;
  body?: string;
  created_at: string;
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
  assignee?: Person;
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
