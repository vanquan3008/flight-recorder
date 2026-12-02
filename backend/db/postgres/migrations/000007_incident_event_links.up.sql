-- incident_events held the same (incident, event) pairs as incident_occurrences, written in the
-- same batch, so every failing event paid for a second row and index entry. Its reader also lacked
-- the event timestamp, so it probed every daily partition of events for each link. Incident events
-- are now read through incident_occurrences, whose occurred_at selects one partition.
BEGIN;

-- 1. Keep links that earlier versions wrote without an occurrence. Only links whose event still
--    exists are kept: the readers join events with an inner join, so the rest were never visible.
INSERT INTO incident_occurrences (id, project_id, incident_id, event_id, occurred_at, created_at)
SELECT gen_random_uuid(), link.project_id, link.incident_id, link.event_id, event.occurred_at, link.created_at
FROM incident_events AS link
JOIN events AS event ON event.project_id = link.project_id AND event.id = link.event_id
WHERE NOT EXISTS (
    SELECT 1 FROM incident_occurrences AS occurrence
    WHERE occurrence.project_id = link.project_id AND occurrence.event_id = link.event_id
)
-- An event linked to two incidents keeps its first link, as (project_id, event_id) allows one.
ON CONFLICT DO NOTHING;

-- 2. Drop the duplicate table.
DROP TABLE incident_events;

-- 3. UNIQUE (project_id, event_id) already allows one occurrence per event, so this index only
--    cost a write per occurrence. IF EXISTS tolerates databases created before the baseline.
ALTER TABLE incident_occurrences DROP CONSTRAINT IF EXISTS incident_occurrences_incident_id_event_id_key;

COMMIT;
