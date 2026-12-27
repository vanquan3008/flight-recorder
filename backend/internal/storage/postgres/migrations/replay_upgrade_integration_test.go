package migrations

import "testing"

func TestUpgradeReplayHistoryFromVersion10Integration(t *testing.T) {
	ctx, endpoint, conn := migrationDatabase(t)
	runner, err := open(ctx, endpoint, Options{}.withDefaults())
	if err != nil {
		t.Fatal(err)
	}
	err = runner.Migrate(10)
	sourceErr, dbErr := runner.Close()
	if err != nil || sourceErr != nil || dbErr != nil {
		t.Fatalf("prepare v10: %v %v %v", err, sourceErr, dbErr)
	}
	_, err = conn.Exec(ctx, `
INSERT INTO projects (id, slug, name) VALUES ('00000000-0000-0000-0000-000000000001', 'legacy', 'Legacy');
INSERT INTO environments (id, project_id, name)
SELECT '00000000-0000-0000-0000-000000000002', id, 'test' FROM projects WHERE slug = 'legacy';
INSERT INTO incidents (id, project_id, environment_id, primary_service, fingerprint, title, severity, status, first_seen_at, last_seen_at)
SELECT '00000000-0000-0000-0000-000000000003', project_id, id, 'api', 'failure', 'legacy', 'ERROR', 'OPEN', now(), now()
FROM environments WHERE id = '00000000-0000-0000-0000-000000000002';
INSERT INTO replay_executions (id, project_id, incident_id, target, status, created_by)
SELECT '00000000-0000-0000-0000-000000000004', project_id, id, 'https://example.test/', 'succeeded', 'operator'
FROM incidents WHERE id = '00000000-0000-0000-0000-000000000003';`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := Run(ctx, endpoint, "up", 0); err != nil {
			t.Fatal(err)
		}
		var status, hash string
		err := conn.QueryRow(ctx, "SELECT status, command_hash FROM replay_executions WHERE id='00000000-0000-0000-0000-000000000004'").Scan(&status, &hash)
		if err != nil || status != "succeeded" || hash != "" {
			t.Fatalf("legacy execution changed: %q %q %v", status, hash, err)
		}
	}
}
