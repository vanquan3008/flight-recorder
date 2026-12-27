package config

import (
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var clickHouseIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

type LogPartition string

const (
	LogPartitionDaily   LogPartition = "daily"
	LogPartitionMonthly LogPartition = "monthly"
	LogPartitionYearly  LogPartition = "yearly"
	LogPartitionWeekly  LogPartition = "weekly"
)

// PartitionExpr returns the ClickHouse PARTITION BY expression for this granularity.
func (p LogPartition) PartitionExpr() string {
	switch p {
	case LogPartitionDaily:
		return "toYYYYMMDD(occurred_at, 'UTC')"
	case LogPartitionMonthly:
		return "toYYYYMM(occurred_at, 'UTC')"
	case LogPartitionYearly:
		return "toYear(occurred_at, 'UTC')"
	default: // weekly
		return "toStartOfWeek(occurred_at, 1, 'UTC')"
	}
}

// ClickHouse block compression methods.
const (
	ClickHouseCompressionLZ4  = "lz4"
	ClickHouseCompressionZSTD = "zstd"
	ClickHouseCompressionNone = "none"
)

// ClickHouseTLSConfig encrypts connections and verifies the server certificate. There is no option
// to skip verification.
type ClickHouseTLSConfig struct {
	Enabled bool `config:"enabled"`
	// CAFile is a PEM bundle that replaces the system certificate pool.
	CAFile string `config:"ca_file"`
}

// ClickHouseConfig configures the native protocol connection pool of the official ClickHouse driver.
type ClickHouseConfig struct {
	// Addresses are host:port pairs of the native TCP port (9000, or 9440 with TLS).
	Addresses []string            `config:"addresses"`
	TLS       ClickHouseTLSConfig `config:"tls"`

	AutoMigrate bool   `config:"auto_migrate"`
	Database    string `config:"database"`
	Username    string `config:"username"`
	Password    string `config:"password"`

	// DialTimeout also bounds the wait for a free connection when the pool is exhausted.
	DialTimeout time.Duration `config:"dial_timeout"`
	ReadTimeout time.Duration `config:"read_timeout"`
	// RequestTimeout bounds one query, statement or insert, including reading its result.
	RequestTimeout time.Duration `config:"request_timeout"`
	MaxConnections int           `config:"max_connections"`
	// MaxIdleConnections of zero keeps up to MaxConnections idle.
	MaxIdleConnections    int           `config:"max_idle_connections"`
	ConnectionMaxLifetime time.Duration `config:"connection_max_lifetime"`
	Compression           string        `config:"compression"`
	// MigrationTimeout bounds one schema migration statement, which may copy a whole table.
	MigrationTimeout time.Duration `config:"migration_timeout"`

	// LogPartition controls the PARTITION BY granularity of the log table.
	// Accepted values: daily, monthly, yearly, weekly (default).
	LogPartition LogPartition `config:"log_partition"`

	// Zero uses the bounded query defaults; these limits do not apply to migrations or inserts.
	QueryMaxMemoryBytes int64 `config:"query_max_memory_bytes"`
	QueryMaxReadBytes   int64 `config:"query_max_read_bytes"`
	QueryMaxJoinBytes   int64 `config:"query_max_join_bytes"`
	QueryMaxGroups      int64 `config:"query_max_groups"`
	QueryMaxThreads     int   `config:"query_max_threads"`
}

func defaultClickHouseConfig() ClickHouseConfig {
	return ClickHouseConfig{
		Database:              "tracepilot",
		Username:              "default",
		DialTimeout:           10 * time.Second,
		ReadTimeout:           30 * time.Second,
		RequestTimeout:        10 * time.Second,
		MaxConnections:        8,
		ConnectionMaxLifetime: time.Hour,
		Compression:           ClickHouseCompressionLZ4,
		MigrationTimeout:      30 * time.Minute,
	}
}

func (configuration Config) validateClickHouse(v *validator) {
	configuration.ClickHouse.validate(v, configuration.App.Production)
	// Reserve 2 connections per event worker + 1 per metric worker + 2 headroom for reads/detection.
	if configuration.Queue.EventWriteSlots()+configuration.Queue.Workers+2 > configuration.ClickHouse.MaxConnections {
		v.add("clickhouse.max_connections", "must reserve two connections per event worker, one per metric worker, plus two")
	}
}

func (c ClickHouseConfig) Validate() error {
	return c.ValidateForEnvironment(false)
}

func (c ClickHouseConfig) ValidateForEnvironment(production bool) error {
	var v validator
	c.validate(&v, production)
	return v.err()
}

func (c ClickHouseConfig) validate(v *validator, production bool) {
	c.validateEndpoint(v, production)
	c.validateDatabase(v)
	c.validateCredentials(v)
	c.validateConnection(v)
	c.validateLogPartition(v)
}

func (c ClickHouseConfig) validateLogPartition(v *validator) {
	switch c.LogPartition {
	case "", LogPartitionWeekly, LogPartitionDaily, LogPartitionMonthly, LogPartitionYearly:
		// valid
	default:
		v.add("clickhouse.log_partition", "must be one of: daily, monthly, yearly, weekly")
	}
}

// validateEndpoint requires at least one address: the application does not fall back to PostgreSQL
// for telemetry storage, nor to a ClickHouse on localhost.
func (c ClickHouseConfig) validateEndpoint(v *validator, production bool) {
	if len(c.Addresses) == 0 {
		v.add("clickhouse.addresses", "at least one host:port address is required")
	}
	for _, address := range c.Addresses {
		if !validClickHouseAddress(address) {
			// The value is not echoed: a mistyped URL may carry credentials.
			v.add("clickhouse.addresses", "each address must be host:port without a scheme, credentials or path")
			break
		}
	}
	if production && !c.TLS.Enabled {
		v.add("clickhouse.tls.enabled", "TLS is required in production")
	}
	if c.TLS.CAFile != "" && !c.TLS.Enabled {
		v.add("clickhouse.tls.ca_file", "requires TLS to be enabled")
	}
}

func validClickHouseAddress(address string) bool {
	if strings.ContainsAny(address, "/@?# \t\r\n") {
		return false
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return false
	}
	number, err := strconv.Atoi(port)
	return err == nil && number >= 1 && number <= 65535
}

func (c ClickHouseConfig) validateDatabase(v *validator) {
	if !clickHouseIdentifier.MatchString(c.Database) {
		v.add("clickhouse.database", "must be a valid database identifier")
	}
}

func (c ClickHouseConfig) validateCredentials(v *validator) {
	if c.Username == "" {
		v.add("clickhouse.username", "username is required")
	}
	if strings.ContainsAny(c.Username+c.Password, "\r\n") {
		v.add("clickhouse.credentials", "credentials must not contain newlines")
	}
}

func (c ClickHouseConfig) validateConnection(v *validator) {
	if c.QueryMaxMemoryBytes < 0 || c.QueryMaxReadBytes < 0 || c.QueryMaxJoinBytes < 0 || c.QueryMaxGroups < 0 {
		v.add("clickhouse.query_limits", "must be nonnegative; zero uses bounded defaults")
	}
	if c.QueryMaxThreads < 0 || c.QueryMaxThreads > 64 {
		v.add("clickhouse.query_max_threads", "must be between 0 (default) and 64")
	}
	if c.DialTimeout <= 0 || c.DialTimeout > time.Minute {
		v.add("clickhouse.dial_timeout", "must be positive and at most 1 minute")
	}
	if c.ReadTimeout <= 0 || c.ReadTimeout > 5*time.Minute {
		v.add("clickhouse.read_timeout", "must be positive and at most 5 minutes")
	}
	if c.RequestTimeout <= 0 || c.RequestTimeout > time.Minute {
		v.add("clickhouse.request_timeout", "must be positive and at most 1 minute")
	}
	if c.MaxConnections < 1 || c.MaxConnections > 64 {
		v.add("clickhouse.max_connections", "must be between 1 and 64")
	}
	if c.MaxIdleConnections < 0 || c.MaxIdleConnections > c.MaxConnections {
		v.add("clickhouse.max_idle_connections", "must be between 0 and max_connections")
	}
	if c.ConnectionMaxLifetime <= 0 {
		v.add("clickhouse.connection_max_lifetime", "must be positive")
	}
	if c.MigrationTimeout < c.RequestTimeout || c.MigrationTimeout > 6*time.Hour {
		v.add("clickhouse.migration_timeout", "must be at least request_timeout and at most 6 hours")
	}
	switch c.Compression {
	case ClickHouseCompressionLZ4, ClickHouseCompressionZSTD, ClickHouseCompressionNone:
	default:
		v.add("clickhouse.compression", "must be one of: lz4, zstd, none")
	}
}
