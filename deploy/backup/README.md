# Backups

One script backs up both stores and reports each success, so [an alert](../monitoring/alerts.yaml) fires when backups stop. Run it on a machine and disk other than the databases'.

| Store | What is kept | You can lose at most |
| --- | --- | --- |
| PostgreSQL | A base backup a day and every change since, written to the backup disk as it happens | Seconds; recovery goes to any moment since the oldest base backup |
| ClickHouse | A full backup a day and an incremental one every 15 minutes | 15 minutes of telemetry plus the time its longest backup takes; a [Collector with a disk queue](../../README.md#collector-with-a-disk-queue) sends what it still holds again |

## Set up

1. **PostgreSQL role.** It needs replication, and writes its reports to one table.

   ```sql
   CREATE ROLE tracepilot_backup LOGIN REPLICATION PASSWORD '<password>' IN ROLE pg_read_all_data;
   GRANT INSERT, UPDATE ON backup_heartbeats TO tracepilot_backup;
   ```

   Allow both of its connections in `pg_hba.conf`, then reload:

   ```
   hostssl replication tracepilot_backup <backup-host>/32 scram-sha-256
   hostssl tracepilot  tracepilot_backup <backup-host>/32 scram-sha-256
   ```

2. **ClickHouse user.** The last grant is for the restore drill.

   ```sql
   CREATE USER tracepilot_backup IDENTIFIED BY '<password>';
   GRANT BACKUP, SELECT ON tracepilot.* TO tracepilot_backup;
   GRANT SELECT ON system.backups TO tracepilot_backup;
   GRANT ALL ON tracepilot_restore_drill.* TO tracepilot_backup;
   ```

   For a directory target, mount [clickhouse-backups.xml](clickhouse-backups.xml) and storage at `/backups` into ClickHouse; an S3 target needs neither.
3. **Start.** Copy `backup.env.example` to `backup.env` and fill it in. Use the image of your PostgreSQL server's major version (`TRACEPILOT_BACKUP_IMAGE`), and put the CA of its certificate in `deploy/backup/certs/`.

   ```bash
   export TRACEPILOT_BACKUP_DIR=/mnt/backup/tracepilot
   docker compose -f deploy/backup/compose.yaml up -d
   docker compose -f deploy/backup/compose.yaml logs --tail 20
   ```

Three services run: `wal` receives PostgreSQL changes, `postgres` and `clickhouse` take the scheduled backups.

- **A managed PostgreSQL** has its own point-in-time recovery. Use that: set `POSTGRES_BASE_EVERY=0`, start only `clickhouse`, and remove the two `store="postgres"` lines from the `TracePilotBackupNotReporting` alert. The job still needs an ordinary connection to PostgreSQL for its reports.
- **Without ClickHouse backups**, leave `CLICKHOUSE_URL` empty and remove the two `store="clickhouse"` lines from that alert.
- **The `wal` service must not stay stopped.** PostgreSQL keeps the changes its replication slot has not received, which fills the database disk. If you remove this job, drop the slot: `SELECT pg_drop_replication_slot('tracepilot_backup')`.

## Check that a restore works

Run this after setup and then monthly. It marks a position in PostgreSQL, restores to exactly that position in a scratch directory on the backup storage, and compares row counts; a gap anywhere in the stored changes makes it fail. It restores ClickHouse into `tracepilot_restore_drill` and compares every table. Both copies are removed afterwards, also when the drill fails. It needs free space for one copy of each.

```bash
docker compose -f deploy/backup/compose.yaml run --rm postgres sh /usr/local/bin/tracepilot-backup verify
```

On a system in use the live side moves on, so a PostgreSQL table fails when its copy differs by more than about 1%, and a ClickHouse table only when its copy is empty. With `-e VERIFY_EXACT=1` they must match; stop TracePilot first, because its own workers write every minute. That mode reads each ClickHouse table whole.

## Restore

**PostgreSQL, to a moment (UTC).** Stop TracePilot. Build a data directory, give it to the `postgres` user, and start PostgreSQL of the same major version on it. It replays up to that moment and opens for writes.

```bash
docker compose -f deploy/backup/compose.yaml run --rm -v /var/lib/postgresql/restored:/restore postgres \
  sh /usr/local/bin/tracepilot-backup restore-postgres /restore '2026-12-25 02:04:06'
chown -R postgres /var/lib/postgresql/restored
```

Leave the time out to recover every change received. Two refusals protect you from a restore that looks complete and is not:

- "WAL is missing before segment …": the stored changes have a hole, and PostgreSQL would open the database at the hole without an error. Restore from a later base backup, or accept the earlier state with `-e RESTORE_ALLOW_GAP=1`.
- PostgreSQL stops with "recovery ended before configured recovery target was reached": the moment is later than the last change stored.

**After a restore, start a new series of backups.** The restored server has no replication slot. When `wal` next starts and finds none, it moves the backups so far to `previous/<time>/` under the backup directory, where they stay for `BACKUP_KEEP_DAYS`, and a new base backup starts at once. The same happens whenever the slot is lost. To restore from such a series, add `-e BACKUP_DIR=/backup/previous/<time>`.

**ClickHouse.** Only when ClickHouse itself lost data: undoing a mistake in PostgreSQL does not need it. Restore the newest backup into an empty database. Names are in `state/clickhouse_full` and `state/clickhouse_last` under the backup directory.

```sql
RESTORE DATABASE tracepilot FROM File('/backups/incr-<stamp>.zip') SETTINGS base_backup = File('/backups/full-<stamp>.zip');
```

Then run both `migrate ... status` commands and check `/health/ready` before sending traffic.

## Limits

- The two stores are not backed up at the same instant. After a restore, an incident may link to telemetry newer than ClickHouse holds; it then shows its shared fields only.
- PostgreSQL base backups older than `BACKUP_KEEP_DAYS` are removed, with the changes only they need. ClickHouse backups are not removed: set a lifecycle rule on the bucket that keeps them longer than `CLICKHOUSE_FULL_EVERY`. An incremental backup needs its full one; if that is gone, the job says so and takes a new full backup.
- A restore copies every change since the base backup into the data directory, whatever moment you ask for. With daily base backups that is at most a day of changes.
- The ClickHouse password is passed to `wget` on its command line, where other accounts of the backup host can read it; storage keys are not. Run the job on a host only operators use.
- The image's `wget` encrypts an `https` ClickHouse address without checking the server certificate. Keep that connection on a private network.
- Backups are as private as the databases. Encrypt the storage, and restrict who can read it.

Tried on PostgreSQL 17 and ClickHouse 26.7 with a directory target and megabytes of data. An S3 target, TLS to PostgreSQL, and restore time at production size are not tried yet.
