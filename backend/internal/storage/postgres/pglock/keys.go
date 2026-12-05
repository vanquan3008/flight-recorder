// Package pglock names every PostgreSQL advisory lock the application takes.
//
// PostgreSQL identifies an advisory lock only by its number, which every session
// of the database shares. Each replica and each release must use the same number
// for the same job: a replica that locks a different number does not exclude the
// others, so a renumbered key would let two releases run the job at once during a
// rolling deploy. Never renumber or reuse a key; retire it and add a new one.
//
// Every key is 7_203_411_NNN. The prefix keeps the keys above the other advisory
// locks in the same database: golang-migrate locks a uint32, below 4_294_967_296,
// and incident fingerprints lock hashtext values, which are int4.
// TestAdvisoryLockKeysLiveInTheRegistry allows such numbers only in this file,
// each once.
package pglock

const (
	// Partitions is retired: it serialized the daily partitions of the events table, which
	// PostgreSQL migration 000008 dropped. Nothing takes it; it stays so its number is never reused.
	Partitions int64 = 7_203_411_001

	// ScopeProvisioning serializes upserting the configured ingestion project and
	// environment. Their rows have several unique keys, so concurrent upserts could
	// collide on one the conflict target does not name.
	ScopeProvisioning int64 = 7_203_411_002

	// Migrations holds PostgreSQL schema migration to one runner, including the
	// creation of the migration journal on a fresh database. It is a session lock,
	// unlike the others, which end with their transaction.
	Migrations int64 = 7_203_411_003

	// ClickHousePartitions serializes dropping expired ClickHouse partitions.
	ClickHousePartitions int64 = 7_203_411_004

	// Membership serializes checks that span several memberships: that a project
	// keeps an active owner, and how many projects one account owns.
	Membership int64 = 7_203_411_005

	// PlatformAdmin keeps the check for an existing super administrator and the
	// insert of a new one together.
	PlatformAdmin int64 = 7_203_411_006

	// Detection lets one replica at a time refresh rollups and evaluate
	// observability incidents.
	Detection int64 = 7_203_411_007
)
