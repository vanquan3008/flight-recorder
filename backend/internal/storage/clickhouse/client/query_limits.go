package client

// readSettings bounds intermediate state as well as the final result. Inserts, schema copies and
// rollup INSERT SELECT statements retain their own settings. Server/user limits still apply.
func (client *Client) readSettings(overrides Settings) Settings {
	cfg := client.configuration
	positive := func(value, fallback int64) int64 {
		if value <= 0 {
			return fallback
		}
		return value
	}
	settings := Settings{
		"max_memory_usage":       positive(cfg.QueryMaxMemoryBytes, 256<<20),
		"max_bytes_to_read":      positive(cfg.QueryMaxReadBytes, 8<<30),
		"max_bytes_in_join":      positive(cfg.QueryMaxJoinBytes, 128<<20),
		"max_rows_to_group_by":   positive(cfg.QueryMaxGroups, 200_000),
		"max_threads":            positive(int64(cfg.QueryMaxThreads), 2),
		"max_result_bytes":       MaxResultBytes,
		"read_overflow_mode":     "throw",
		"join_overflow_mode":     "throw",
		"group_by_overflow_mode": "throw",
		"result_overflow_mode":   "throw",
	}
	// Per-call settings control streaming block size, never weaken the resource budgets.
	for key, value := range overrides {
		if _, protected := settings[key]; !protected {
			settings[key] = value
		}
	}
	return settings
}
