-- PostgreSQL keeps administration and incident workflow only. The failing spans and logs that
-- incidents link to now live in ClickHouse (tracepilot_failure_events), and incident timelines
-- read them there by the event_id and occurred_at kept in incident_occurrences.
--
-- Dropping the partitioned parent drops every daily partition and events_default with it.
-- Timelines of existing incidents fall back to the incident's own fields for these events.
DROP TABLE IF EXISTS events;
