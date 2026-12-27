-- Step 2 of 4. The exchange is atomic, so writers never see a missing table, and new logs land in the
-- new layout from here on. The old logs are now in tracepilot_log_records_previous.
-- Running this twice would swap back; a failure marks the journal dirty, which blocks reruns.
EXCHANGE TABLES tracepilot_log_records AND tracepilot_log_records_previous
