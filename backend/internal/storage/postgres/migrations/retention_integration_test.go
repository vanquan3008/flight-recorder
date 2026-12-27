package migrations

import "testing"

// Before the branches merged, one version 11 introduced hours instead of replay hashes.
func TestUpgradeExistingHourlyRetentionIntegration(t *testing.T) {
	ctx, endpoint, conn := migrationDatabase(t)
	runner, err := open(ctx, endpoint, Options{}.withDefaults())
	if err != nil {
		t.Fatal(err)
	}
	err = runner.Migrate(11)
	sourceErr, dbErr := runner.Close()
	if err != nil || sourceErr != nil || dbErr != nil {
		t.Fatalf("prepare v11: %v %v %v", err, sourceErr, dbErr)
	}
	_, err = conn.Exec(ctx, `
ALTER TABLE replay_executions DROP COLUMN command_hash;
ALTER TABLE projects DROP COLUMN telemetry_retention_days;
ALTER TABLE projects ADD COLUMN telemetry_retention_hours integer CHECK (telemetry_retention_hours BETWEEN 1 AND 2562047);
INSERT INTO projects(id, slug, name, telemetry_retention_hours)
VALUES ('00000000-0000-0000-0000-000000000001', 'hourly', 'Hourly', 25);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, endpoint, "up", 0); err != nil {
		t.Fatal(err)
	}
	var hours int
	if err := conn.QueryRow(ctx, "SELECT telemetry_retention_hours FROM projects WHERE slug = 'hourly'").Scan(&hours); err != nil || hours != 25 {
		t.Fatalf("upgraded retention = %d hours, want 25: %v", hours, err)
	}
	if _, err := conn.Exec(ctx, "SELECT command_hash FROM replay_executions LIMIT 0"); err != nil {
		t.Fatal(err)
	}
}

// Going from days to hours keeps every policy's length; going back never shortens one.
func TestRetentionHoursMigrationKeepsPoliciesIntegration(t *testing.T) {
	ctx, endpoint, connection := migrationDatabase(t)
	if _, err := Run(ctx, endpoint, "up", 0); err != nil {
		t.Fatal(err)
	}
	target, err := CurrentVersion()
	if err != nil {
		t.Fatal(err)
	}
	toDays := func() {
		t.Helper()
		if _, err := Run(ctx, endpoint, "down", int(target)-10); err != nil {
			t.Fatal(err)
		}
	}
	policies := func(column string) (inherited, short, longest *int32) {
		t.Helper()
		if err := connection.QueryRow(ctx, "SELECT max("+column+") FILTER (WHERE slug = 'inherited'), max("+column+") FILTER (WHERE slug = 'short'), max("+column+") FILTER (WHERE slug = 'longest') FROM projects").
			Scan(&inherited, &short, &longest); err != nil {
			t.Fatal(err)
		}
		return inherited, short, longest
	}
	toDays()
	if _, err := connection.Exec(ctx, `INSERT INTO projects(id, slug, name, telemetry_retention_days) VALUES
('00000000-0000-0000-0000-000000000001', 'inherited', 'Inherited', NULL),
('00000000-0000-0000-0000-000000000002', 'short', 'Short', 3),
('00000000-0000-0000-0000-000000000003', 'longest', 'Longest', 106751)`); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, endpoint, "up", 0); err != nil {
		t.Fatal(err)
	}
	if inherited, short, longest := policies("telemetry_retention_hours"); inherited != nil || *short != 72 || *longest != 106751*24 {
		t.Fatalf("hours = %v, %d, %d", inherited, *short, *longest)
	}
	if _, err := connection.Exec(ctx, "UPDATE projects SET telemetry_retention_hours = 0 WHERE slug = 'short'"); err == nil {
		t.Fatal("a policy of zero hours was accepted")
	}
	if _, err := connection.Exec(ctx, "UPDATE projects SET telemetry_retention_hours = CASE slug WHEN 'short' THEN 25 ELSE 2562047 END WHERE slug <> 'inherited'"); err != nil {
		t.Fatal(err)
	}
	toDays()
	if inherited, short, longest := policies("telemetry_retention_days"); inherited != nil || *short != 2 || *longest != 106751 {
		t.Fatalf("days = %v, %d, %d", inherited, *short, *longest)
	}
}
