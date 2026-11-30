-- Step 2 of 4. The exchange is atomic, so writers never see a missing table, and new points land in
-- the hourly layout from here on. The old points are now in tracepilot_metric_points_previous.
-- Running this twice would swap back; a failure marks the journal dirty, which blocks reruns.
EXCHANGE TABLES tracepilot_metric_points AND tracepilot_metric_points_previous
