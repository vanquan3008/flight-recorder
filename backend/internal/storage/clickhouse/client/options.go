package client

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"slices"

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
		Settings:        clickhouse.Settings{"max_execution_time": max(1, int(configuration.RequestTimeout.Seconds()))},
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
