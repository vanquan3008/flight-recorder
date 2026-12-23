package migrations

import "testing"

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
