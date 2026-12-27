#!/bin/sh
# Backs up TracePilot's two stores. Runs in the postgres image, which has the PostgreSQL tools and wget.
#   wal                           stream PostgreSQL WAL as it is written (recovery to any moment)
#   run [postgres|clickhouse]     take base and ClickHouse backups on a schedule (both by default)
#   postgres | clickhouse         take one backup now
#   restore-postgres DIR [TIME]   rebuild a data directory as of TIME, UTC as "2026-12-25 10:00:00" (default: all WAL)
#   verify                        restore both stores beside the live ones and compare them (VERIFY_EXACT=1 on a quiet system)
# PostgreSQL is reached through the libpq variables (PGHOST, PGUSER, PGPASSWORD, PGDATABASE). See README.md.
set -eu

BACKUP_DIR=${BACKUP_DIR:-/backup}
KEEP_DAYS=${BACKUP_KEEP_DAYS:-7}
SLOT=${POSTGRES_WAL_SLOT:-tracepilot_backup}
BASE_EVERY=${POSTGRES_BASE_EVERY:-86400} # 0 takes no base backups (a managed PostgreSQL with its own recovery)
CH_URL=${CLICKHOUSE_URL:-}
CH_DATABASE=${CLICKHOUSE_DATABASE:-tracepilot}
# Where ClickHouse writes, as it sees it; {name} becomes the backup's name. For example
# S3('https://bucket.s3.amazonaws.com/tracepilot/{name}', 'key', 'secret') or File('/backups/{name}.zip').
CH_TARGET=${CLICKHOUSE_BACKUP_TARGET:-"File('/backups/{name}.zip')"}
CH_FULL_EVERY=${CLICKHOUSE_FULL_EVERY:-86400}
CH_INCREMENT_EVERY=${CLICKHOUSE_INCREMENT_EVERY:-900}
WAL_DIR=$BACKUP_DIR/wal
BASE_DIR=$BACKUP_DIR/base
STATE_DIR=$BACKUP_DIR/state
TAB=$(printf '\t')

log() { echo "$(date -u +%FT%TZ) $*"; }
stamp() { date -u +%Y%m%dT%H%M%SZ; }
sql() { psql -X -q -t -A -v ON_ERROR_STOP=1 -c "$1"; }
# before A B: A sorts strictly before B, byte by byte. Not expr: it reads a name made of digits as a number,
# drops its leading zeros, and then puts WAL segment ...0A before ...07.
before() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | LC_ALL=C sort | head -n 1)" = "$1" ]; }
wal_content() { tr -d '\000' < "$1" | wc -c; }
has_files() { [ -n "$(find "$@" -mindepth 1 -maxdepth 1 2>/dev/null | head -n 1)" ]; }

# heartbeat STORE KIND BYTES EPOCH: what /metrics reads, so an alert fires when backups stop.
heartbeat() {
  sql "INSERT INTO backup_heartbeats (store, kind, size_bytes, finished_at) VALUES ('$1', '$2', $3, to_timestamp($4))
       ON CONFLICT (store, kind) DO UPDATE SET finished_at = EXCLUDED.finished_at, size_bytes = EXCLUDED.size_bytes" >/dev/null
}

# report STORE KIND BYTES: queue the news of a finished backup. A backup exists whether or not PostgreSQL
# can be told right now, so a failed report is retried and never answered with another backup.
report() { echo "$1 $2 ${3:-0} $(date +%s)" > "$STATE_DIR/report_$1_$2"; flush_reports; }
flush_reports() {
  # Every name here is its own: shell variables are shared with the function that called.
  for pending in "$STATE_DIR"/report_*; do
    [ -f "$pending" ] || continue
    read -r r_store r_kind r_bytes r_at < "$pending" || true
    case "${r_bytes:-}${r_at:-}" in '' | *[!0-9]*) rm -f "$pending"; continue ;; esac
    if heartbeat "$r_store" "$r_kind" "$r_bytes" "$r_at" 2>/dev/null; then rm -f "$pending"; else log "the $r_store $r_kind backup is not reported yet; it will be retried"; return 0; fi
  done
}

# clickhouse QUERY [URL-PARAMETERS]. The query travels in a file: storage keys inside it must not show in the process list.
clickhouse() {
  query=$(mktemp) && printf '%s' "$1" > "$query" || return 1
  status=0
  wget -q -T "${CLICKHOUSE_HTTP_TIMEOUT:-120}" -O - --header "X-ClickHouse-User: ${CLICKHOUSE_USER:-default}" --header "X-ClickHouse-Key: ${CLICKHOUSE_PASSWORD:-}" \
    --post-file "$query" "$CH_URL/?database=$CH_DATABASE${2:+&$2}" || status=$?
  rm -f "$query"
  return $status
}
target() { echo "$CH_TARGET" | sed "s|{name}|$1|g"; }

# finished ID: BACKUP and RESTORE run in the background on the server, however long they take; this waits for the
# outcome and leaves the size in $operation_size. A connection held open for hours would be cut by any timeout on the way.
finished() {
  deadline=$(($(date +%s) + ${CLICKHOUSE_BACKUP_TIMEOUT:-43200})); misses=0
  while :; do
    if row=$(clickhouse "SELECT status, compressed_size, replaceRegexpAll(substring(error, 1, 240), '\\s+', ' ') FROM system.backups WHERE id = '$1' FORMAT TSV"); then
      misses=0
      case ${row%%"$TAB"*} in
        BACKUP_CREATED | RESTORED) rest=${row#*"$TAB"}; operation_size=${rest%%"$TAB"*}; return 0 ;;
        *FAILED | *CANCELLED) operation_error=${row##*"$TAB"}; log "ClickHouse: $operation_error"; return 1 ;;
        '') log "ClickHouse no longer knows operation $1; it may have restarted"; return 1 ;;
      esac
    elif misses=$((misses + 1)) && [ $misses -ge 12 ]; then
      log "ClickHouse stopped answering while operation $1 ran"; return 1
    fi
    [ "$(date +%s)" -lt "$deadline" ] || { log "operation $1 did not finish in time"; return 1; }
    sleep "${CLICKHOUSE_POLL_EVERY:-5}"
  done
}
# background STATEMENT: start a BACKUP or RESTORE and wait for it.
background() {
  operation_error=
  started=$(clickhouse "$1 ASYNC") || { log "ClickHouse refused to start the ${1%% *}"; return 1; }
  finished "${started%%"$TAB"*}"
}

stream_wal() {
  mkdir -p "$WAL_DIR" "$STATE_DIR"
  # Without its slot the server kept nothing for us: the changes since the last segment received are gone, and
  # what is stored cannot be continued. Set it aside whole, and start a new series with a new base backup.
  if [ "$(sql "SELECT count(*) FROM pg_replication_slots WHERE slot_name = '$SLOT'")" = 0 ] && has_files "$WAL_DIR" "$BASE_DIR"; then
    old=$BACKUP_DIR/previous/$(stamp)
    mkdir -p "$old" && mv "$WAL_DIR" "$old/wal" && mkdir -p "$WAL_DIR"
    [ ! -d "$BASE_DIR" ] || mv "$BASE_DIR" "$old/base"
    rm -f "$STATE_DIR/postgres_at"
    log "slot $SLOT is missing on the server, so the stored WAL has a gap after its last segment. The backups so far are kept in $old; a new base backup starts now"
  fi
  pg_receivewal --slot="$SLOT" --create-slot --if-not-exists
  # --synchronous: each change is on this disk, and acknowledged to the server, as it arrives.
  pg_receivewal --slot="$SLOT" --directory="$WAL_DIR" --synchronous --no-loop &
  receiver=$!
  trap 'kill $receiver 2>/dev/null; exit 0' TERM INT
  log "streaming WAL to $WAL_DIR through slot $SLOT"
  while :; do
    sleep "${POSTGRES_WAL_CHECK_EVERY:-30}" &
    wait $! || true
    # Only our own running receiver counts: somebody else holding the slot stores nothing here.
    kill -0 $receiver 2>/dev/null || break
    if [ "$(sql "SELECT active FROM pg_replication_slots WHERE slot_name = '$SLOT'" 2>/dev/null)" = t ]; then
      heartbeat postgres wal "$(du -sk "$WAL_DIR" | awk '{print $1 * 1024}')" "$(date +%s)" 2>/dev/null || log "the WAL heartbeat was not recorded"
    fi
  done
  log "the WAL stream stopped"
  exit 1
}

# Keep every base backup of the last KEEP_DAYS and always the newest; then drop the WAL none of them needs.
prune_postgres() {
  for old in $(find "$BASE_DIR" -mindepth 1 -maxdepth 1 -type d -mtime +"$KEEP_DAYS" ! -name "$1" ! -name '*.partial'); do rm -rf "$old"; done
  [ ! -d "$BACKUP_DIR/previous" ] || find "$BACKUP_DIR/previous" -mindepth 1 -maxdepth 1 -type d -mtime +"$KEEP_DAYS" -exec rm -rf {} +
  for dir in $(find "$BASE_DIR" -mindepth 1 -maxdepth 1 -type d ! -name '*.partial' | sort); do
    [ -s "$dir/START_WAL" ] || continue
    pg_archivecleanup "$WAL_DIR" "$(cat "$dir/START_WAL")"
    return
  done
}

# Inside "a && b" the shell does not stop at a failing command, so every step that matters says so itself:
# a backup that failed must never be recorded as taken.
backup_postgres() {
  name=$(stamp); work=$BASE_DIR/$name.partial
  mkdir -p "$BASE_DIR" "$WAL_DIR" "$STATE_DIR" && rm -rf "$BASE_DIR"/*.partial || return 1
  # Recovery from this backup needs WAL from this file on.
  start=$(sql "SELECT pg_walfile_name(pg_current_wal_lsn())") || return 1
  pg_basebackup --pgdata="$work" --format=tar --gzip --wal-method=stream --checkpoint=fast --label="tracepilot $name" || return 1
  # END is when the backup was complete: a restore to an earlier moment cannot start from it.
  echo "$start" > "$work/START_WAL" && stamp > "$work/END" && sync && mv "$work" "$BASE_DIR/$name" || return 1
  # From here the backup exists. Nothing below may make the scheduler take it again.
  date +%s > "$STATE_DIR/postgres_at"
  report postgres base "$(du -sk "$BASE_DIR/$name" | awk '{print $1 * 1024}')"
  log "PostgreSQL base backup $name"
  prune_postgres "$name" || log "old PostgreSQL backups were not pruned"
}

backup_clickhouse() {
  [ -n "$CH_URL" ] || { log "CLICKHOUSE_URL is not set"; return 1; }
  mkdir -p "$STATE_DIR" || return 1
  now=$(date +%s); name=full-$(stamp); kind=full; base=
  if [ -s "$STATE_DIR/clickhouse_full" ]; then
    read -r full_name full_at < "$STATE_DIR/clickhouse_full" || true
    case ${full_at:-} in '' | *[!0-9]*) full_at=0 ;; esac
    if [ $((now - full_at)) -lt "$CH_FULL_EVERY" ]; then
      kind=increment; name=incr-$(stamp); base=" SETTINGS base_backup = $(target "$full_name")"
    fi
  fi
  if ! background "BACKUP DATABASE \`$CH_DATABASE\` TO $(target "$name")$base"; then
    # An incremental whose full backup is gone from the storage can never succeed; the next attempt is a full one.
    case ${operation_error:-} in *BACKUP_NOT_FOUND*) rm -f "$STATE_DIR/clickhouse_full" ;; esac
    return 1
  fi
  [ "$kind" = increment ] || echo "$name $now" > "$STATE_DIR/clickhouse_full"
  echo "$name" > "$STATE_DIR/clickhouse_last"
  date +%s > "$STATE_DIR/clickhouse_at"
  [ "$kind" = increment ] || report clickhouse full "${operation_size:-0}"
  report clickhouse increment "${operation_size:-0}"
  log "ClickHouse $kind backup $name"
}

# due FILE SECONDS: true when FILE is missing, unreadable, or older than SECONDS.
due() {
  last=$(cat "$1" 2>/dev/null) || return 0
  case $last in '' | *[!0-9]*) return 0 ;; esac
  [ $(($(date +%s) - last)) -ge "$2" ]
}
run() {
  only=${1:-}
  mkdir -p "$STATE_DIR"
  log "PostgreSQL base backup every ${BASE_EVERY}s; ClickHouse every ${CH_INCREMENT_EVERY}s, full every ${CH_FULL_EVERY}s${only:+; this service handles $only only}"
  # A stop lets the backup in hand finish and be recorded; the shell acts on the signal once the running command returns.
  stopping=
  trap 'stopping=1' TERM INT
  while [ -z "$stopping" ]; do
    pause=20
    flush_reports
    if [ "$only" != clickhouse ] && [ "$BASE_EVERY" -gt 0 ] && due "$STATE_DIR/postgres_at" "$BASE_EVERY"; then
      backup_postgres || { log "PostgreSQL backup FAILED"; pause=60; }
    fi
    if [ "$only" != postgres ] && [ -n "$CH_URL" ] && [ -z "$stopping" ] && due "$STATE_DIR/clickhouse_at" "$CH_INCREMENT_EVERY"; then
      backup_clickhouse || { log "ClickHouse backup FAILED"; pause=60; }
    fi
    [ -n "$stopping" ] || { sleep $pause & wait $! || true; }
  done
}

# wal_gap DIR: print the first missing segment between the oldest and newest in DIR, if any. A restore that
# meets a gap opens the database there, without the later changes and without an error.
wal_gap() {
  segments=$(find "$1" -maxdepth 1 -type f | sed 's|.*/||' | grep -E '^[0-9A-F]{24}$' | sort)
  [ -n "$segments" ] || return 0
  [ "$(echo "$segments" | cut -c1-8 | sort -u | wc -l)" = 1 ] || return 0 # several timelines: PostgreSQL follows the history files
  per_log=$((4294967296 / $(stat -c %s "$1/$(echo "$segments" | head -n 1)")))
  expected=
  for segment in $segments; do
    number=$((0x$(echo "$segment" | cut -c9-16) * per_log + 0x$(echo "$segment" | cut -c17-24)))
    if [ -n "$expected" ] && [ "$number" != "$expected" ]; then echo "$segment"; return 0; fi
    expected=$((number + 1))
  done
}

# restore_postgres DIR [TIME]; $target_lsn, when set, stops at that position instead.
restore_postgres() {
  data=$1; at=${2:-}; wanted=
  [ -z "$(ls -A "$data" 2>/dev/null)" ] || { log "$data is not empty"; return 1; }
  [ -z "$at" ] || wanted=$(date -u -d "$at" +%Y%m%dT%H%M%SZ) || { log "give the time in UTC as 'YYYY-MM-DD hh:mm:ss'"; return 1; }
  # The newest base backup that was complete before the moment asked for.
  base=
  for dir in $(find "$BASE_DIR" -mindepth 1 -maxdepth 1 -type d ! -name '*.partial' | sort -r); do
    [ -s "$dir/END" ] && [ -s "$dir/START_WAL" ] || continue
    if [ -z "$wanted" ] || ! before "$wanted" "$(cat "$dir/END")"; then base=$dir; break; fi
  done
  [ -n "$base" ] || { log "no base backup was complete before ${at:-now}; the oldest one starts the period that can be restored"; return 1; }
  mkdir -p "$data" && chmod 700 "$data" && tar -xzf "$base/base.tar.gz" -C "$data" && tar -xzf "$base/pg_wal.tar.gz" -C "$data/pg_wal" || return 1
  rm -f "$data/standby.signal"
  # Copy the WAL the backup needs into the data directory, so that it can be read whoever owns the backup
  # storage and the directory can move to another machine.
  start=$(cat "$base/START_WAL")
  for file in "$WAL_DIR"/*; do
    [ -f "$file" ] || continue
    segment=$(basename "$file" .partial)
    if before "$segment" "$start"; then continue; fi
    # The segment still being written is stored as .partial, whole up to its last record. The base backup may
    # carry its own copy of that segment: shorter, cut off where the backup ended, or longer, if the stream
    # stalled before the backup ran. Both are padded with zeros, so the one with more content is the longer.
    case $file in *.partial)
      if [ -e "$data/pg_wal/$segment" ] && [ "$(wal_content "$file")" -le "$(wal_content "$data/pg_wal/$segment")" ]; then continue; fi ;;
    esac
    cp "$file" "$data/pg_wal/$segment" || return 1
  done
  gap=$(wal_gap "$data/pg_wal")
  if [ -n "$gap" ] && [ -z "${RESTORE_ALLOW_GAP:-}" ]; then
    log "WAL is missing before segment $gap, so this restore would silently stop there, short of ${at:-the newest change}. Restore from a later base backup, or set RESTORE_ALLOW_GAP=1 to accept the earlier state"
    return 1
  fi
  # PostgreSQL insists on a restore_command; this one sends it to the files copied above. Every target is
  # written out, so that none left in the backed-up configuration by an earlier recovery applies. The one in
  # use comes last: PostgreSQL refuses a setting that clears one target while another is in force.
  sed -i '/^[[:space:]]*\(recovery_target\|restore_command\)/d' "$data/postgresql.auto.conf"
  {
    echo "restore_command = 'false'"
    echo "recovery_target_action = 'promote'"
    echo "recovery_target_timeline = 'latest'"
    for unused in recovery_target recovery_target_name recovery_target_xid; do echo "$unused = ''"; done
    if [ -n "${target_lsn:-}" ]; then
      echo "recovery_target_time = ''"
      echo "recovery_target_lsn = '$target_lsn'"
    else
      echo "recovery_target_lsn = ''"
      echo "recovery_target_time = '${at:+$at+00}'"
    fi
  } >> "$data/postgresql.auto.conf"
  touch "$data/recovery.signal"
  log "restored $(basename "$base") into $data${at:+, to replay until $at}; start PostgreSQL $(cat "$data/PG_VERSION") on it"
}

# same LIVE RESTORED: equal; on a system in use, within 1% and never empty where the live table is not.
same() {
  [ "$1" = "$2" ] && return 0
  [ -z "${VERIFY_EXACT:-}" ] || return 1
  awk -v a="$1" -v b="$2" 'BEGIN { d = a - b; if (d < 0) d = -d; exit !(b > 0 && d <= a / 100 + 2) }'
}

verify() {
  failed=0; scratch=; drill_database=
  cleanup() {
    [ -z "$scratch" ] || { gosu postgres pg_ctl -D "$scratch/data" -m immediate stop >/dev/null 2>&1 || true; rm -rf "$scratch"; }
    [ -z "$drill_database" ] || clickhouse "DROP DATABASE IF EXISTS \`$drill_database\` SYNC" "max_table_size_to_drop=0&max_partition_size_to_drop=0" >/dev/null || log "could not drop $drill_database in ClickHouse; drop it by hand"
  }
  trap cleanup EXIT
  if [ "$BASE_EVERY" -gt 0 ]; then
    tables="users projects project_members ingest_tokens incidents audit_events alert_rules webhooks"
    live=$(sql "SELECT concat_ws(' ', $(for table in $tables; do printf '(SELECT count(*) FROM %s),' "$table"; done) '')") || return 1
    # Mark a position, then write past it: the restore must replay up to the mark, which proves that the WAL
    # received reaches that far without a gap.
    target_lsn=$(sql "SELECT pg_current_wal_insert_lsn()") || return 1
    sql "SELECT pg_current_xact_id()" >/dev/null && reached=$(sql "SELECT pg_current_wal_flush_lsn()") || return 1
    waited=0
    until [ "$(sql "SELECT COALESCE(bool_or(active AND restart_lsn >= '$reached'), false) FROM pg_replication_slots WHERE slot_name = '$SLOT'")" = t ]; do
      waited=$((waited + 2))
      [ $waited -le "${VERIFY_WAL_WAIT:-120}" ] || { log "the WAL stream has not received position $reached: it is stopped or behind. restore drill FAILED"; return 1; }
      sleep 2
    done
    # On the backup storage: there is room for a copy there, and none is promised inside the container.
    scratch=$(mktemp -d -p "$BACKUP_DIR" verify.XXXXXX) && mkdir "$scratch/data" || return 1
    restore_postgres "$scratch/data" && chown -R postgres "$scratch" || return 1
    gosu postgres pg_ctl -D "$scratch/data" -l "$scratch/log" -o "-c listen_addresses= -c unix_socket_directories=$scratch -p 54329 -c archive_mode=off -c fsync=off" -w -t "${VERIFY_TIMEOUT:-1800}" start >/dev/null \
      || { grep -E 'FATAL|PANIC' "$scratch/log" | tail -n 3; log "PostgreSQL did not recover to position $target_lsn. restore drill FAILED"; return 1; }
    restored=$(psql -X -q -t -A -h "$scratch" -p 54329 -U "$PGUSER" -d "$PGDATABASE" -c "SELECT concat_ws(' ', $(for table in $tables; do printf '(SELECT count(*) FROM %s),' "$table"; done) '')") || return 1
    position=1
    for table in $tables; do
      a=$(echo "$live" | cut -d' ' -f$position); b=$(echo "$restored" | cut -d' ' -f$position); position=$((position + 1))
      same "$a" "$b" || failed=1
      log "postgres $table: live $a, restored $b"
    done
    gosu postgres pg_ctl -D "$scratch/data" -m fast -w stop >/dev/null || true
    rm -rf "$scratch"; scratch=
  fi
  if [ -n "$CH_URL" ]; then
    read -r full_name _ < "$STATE_DIR/clickhouse_full" && last=$(cat "$STATE_DIR/clickhouse_last") || { log "no ClickHouse backup is recorded in $STATE_DIR. restore drill FAILED"; return 1; }
    drill_database=${CH_DATABASE}_restore_drill
    clickhouse "DROP DATABASE IF EXISTS \`$drill_database\` SYNC" "max_table_size_to_drop=0&max_partition_size_to_drop=0" >/dev/null || return 1
    settings=; [ "$last" = "$full_name" ] || settings=" SETTINGS base_backup = $(target "$full_name")"
    background "RESTORE DATABASE \`$CH_DATABASE\` AS \`$drill_database\` FROM $(target "$last")$settings" || { log "ClickHouse could not restore $last. restore drill FAILED"; return 1; }
    for item in $(clickhouse "SELECT concat(name, ':', engine) FROM system.tables WHERE database = '$CH_DATABASE' AND engine LIKE '%MergeTree' ORDER BY name"); do
      table=${item%%:*}; final=
      # Engines that fold rows together on merge hold a different number of raw rows from one minute to the
      # next. An exact comparison counts the folded rows, which reads the whole table.
      [ -z "${VERIFY_EXACT:-}" ] || [ "${item#*:}" = MergeTree ] || final=" FINAL"
      a=$(clickhouse "SELECT count() FROM \`$CH_DATABASE\`.\`$table\`$final") && b=$(clickhouse "SELECT count() FROM \`$drill_database\`.\`$table\`$final") || { failed=1; log "clickhouse $table could not be counted"; continue; }
      if [ -n "${VERIFY_EXACT:-}" ]; then same "$a" "$b" || failed=1; elif [ "$a" -gt 0 ] && [ "$b" -eq 0 ]; then failed=1; fi
      log "clickhouse $table: live $a, restored $b"
    done
  fi
  [ $failed = 0 ] && log "restore drill passed" || { log "restore drill FAILED"; return 1; }
}

case ${1:-} in
  wal) stream_wal ;;
  run) run "${2:-}" ;;
  postgres) backup_postgres ;;
  clickhouse) backup_clickhouse ;;
  restore-postgres) restore_postgres "${2:?give an empty directory}" "${3:-}" ;;
  verify) verify ;;
  *) sed -n '2,8p' "$0"; exit 2 ;;
esac
