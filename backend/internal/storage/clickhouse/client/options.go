package client

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/vanquan3008/tracepilot/internal/config"
)

// driverOptions translates the configuration into driver options for one database.
func driverOptions(configuration config.ClickHouseConfig, database string) (*clickhouse.Options, error) {
	idle := configuration.MaxIdleConnections
	if idle == 0 {
		idle = configuration.MaxConnections
	}
	options := &clickhouse.Options{
		Protocol: clickhouse.Native,
		Addr:     slices.Clone(configuration.Addresses),
		Auth:     clickhouse.Auth{Database: database, Username: configuration.Username, Password: configuration.Password},
		// The driver bounds the native handshake by the dial timeout, not by the context, so a
		// silent server must not be able to hold a request past its request timeout.
		DialTimeout:     min(configuration.DialTimeout, configuration.RequestTimeout),
		ReadTimeout:     configuration.ReadTimeout,
		MaxOpenConns:    configuration.MaxConnections,
		MaxIdleConns:    idle,
		ConnMaxLifetime: configuration.ConnectionMaxLifetime,
		Settings:        clickhouse.Settings{"max_execution_time": executionSeconds(configuration.RequestTimeout)},
	}
	switch configuration.Compression {
	case config.ClickHouseCompressionLZ4:
		options.Compression = &clickhouse.Compression{Method: clickhouse.CompressionLZ4}
	case config.ClickHouseCompressionZSTD:
		options.Compression = &clickhouse.Compression{Method: clickhouse.CompressionZSTD}
	}
	if configuration.TLS.Enabled {
		tlsConfiguration, err := tlsSettings(configuration.TLS)
		if err != nil {
			return nil, err
		}
		options.TLS = tlsConfiguration
	}
	return options, nil
}

// schemaSettings are the settings of one schema migration statement.
//
// Every connection carries max_execution_time from the request timeout, and the
// server, not the client, enforces it. A migration such as 000012, which copies a
// whole table with INSERT … SELECT, would be stopped there long before the
// migration timeout the client waits for, leaving the journal dirty. The statement
// therefore raises the limit to the migration timeout; query settings follow the
// connection's and override them. A TTL change only applies to new data:
// materializing it would rewrite historical parts.
func schemaSettings(configuration config.ClickHouseConfig) Settings {
	return Settings{
		"max_execution_time":           executionSeconds(configuration.MigrationTimeout),
		"materialize_ttl_after_modify": 0,
	}
}

// executionSeconds converts a timeout to the whole seconds of max_execution_time,
// at least one, since zero would mean no limit.
func executionSeconds(timeout time.Duration) int {
	return max(1, int(timeout.Seconds()))
}

// tlsSettings always verifies the server certificate.
func tlsSettings(configuration config.ClickHouseTLSConfig) (*tls.Config, error) {
	settings := &tls.Config{MinVersion: tls.VersionTLS12}
	if configuration.CAFile == "" {
		return settings, nil
	}
	bundle, err := os.ReadFile(configuration.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read ClickHouse CA file: %w", err)
	}
	settings.RootCAs = x509.NewCertPool()
	if !settings.RootCAs.AppendCertsFromPEM(bundle) {
		return nil, errors.New("ClickHouse CA file holds no certificate")
	}
	return settings, nil
}
