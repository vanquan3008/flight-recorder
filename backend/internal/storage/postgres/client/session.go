package client

import (
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
)

const applicationName = "tracepilot"

// applySessionParameters sets defaults without overriding URL query parameters.
func applySessionParameters(connection *pgx.ConnConfig, configuration config.DatabaseConfig) {
	if connection.RuntimeParams == nil {
		connection.RuntimeParams = make(map[string]string)
	}
	parameters := map[string]string{"application_name": applicationName, "jit": "off"}
	for name, limit := range map[string]time.Duration{
		"statement_timeout":                   configuration.StatementTimeout,
		"lock_timeout":                        configuration.LockTimeout,
		"idle_in_transaction_session_timeout": configuration.IdleInTransactionTimeout,
	} {
		if limit > 0 {
			parameters[name] = strconv.FormatInt(limit.Milliseconds(), 10)
		}
	}
	for name, value := range parameters {
		if _, fromURL := connection.RuntimeParams[name]; !fromURL {
			connection.RuntimeParams[name] = value
		}
	}
}
