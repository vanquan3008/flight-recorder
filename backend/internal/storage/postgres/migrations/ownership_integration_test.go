package migrations

import "testing"

// A rotated token and its successor share a name, which the schema before rotation forbids.
func TestRotatedTokensSurviveTheWayBackIntegration(t *testing.T) {
	ctx, endpoint, connection := migrationDatabase(t)
	if _, err := Run(ctx, endpoint, "up", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `
WITH project AS (INSERT INTO projects(id, slug, name) VALUES ('00000000-0000-0000-0000-000000000001', 'p', 'P') RETURNING id)
INSERT INTO ingest_tokens(id, project_id, name, expires_at, replaced_by)
SELECT token.id::uuid, project.id, repeat('n', 64), now() + interval '1 day', token.next::uuid FROM project, (VALUES
('01900000-0000-7000-8000-000000000001', '01900001-0000-7000-8000-000000000002'),
('01900001-0000-7000-8000-000000000002', '01900002-0000-7000-8000-000000000003'),
('01900002-0000-7000-8000-000000000003', NULL)) AS token(id, next)`); err != nil {
		t.Fatal(err)
	}
	target, err := CurrentVersion()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := Run(ctx, endpoint, "down", int(target)-12); err != nil {
			t.Fatal(err)
		}
		var names, longest, current int
		if err := connection.QueryRow(ctx, "SELECT count(DISTINCT name), max(length(name)), count(*) FILTER (WHERE name = repeat('n', 64)) FROM ingest_tokens").Scan(&names, &longest, &current); err != nil {
			t.Fatal(err)
		}
		if names != 3 || longest > 64 || current != 1 {
			t.Fatalf("%d distinct names, longest %d, %d with the original name; want 3, at most 64, and 1", names, longest, current)
		}
		if _, err := Run(ctx, endpoint, "up", 0); err != nil {
			t.Fatal(err)
		}
	}
}
