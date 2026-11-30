package config

import (
	"strings"
	"testing"
	"time"
)

func validClickHouse() ClickHouseConfig {
	cfg := defaultConfig().ClickHouse
	cfg.Addresses = []string{"logs.example.com:9440", "[::1]:9000"}
	cfg.TLS.Enabled = true
	return cfg
}

func TestClickHouseValidation(t *testing.T) {
	base := validClickHouse()
	if err := base.ValidateForEnvironment(true); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*ClickHouseConfig){
		func(c *ClickHouseConfig) { c.Addresses = []string{"http://private.example.com:8123"} },
		func(c *ClickHouseConfig) { c.Addresses = []string{"user:private@example.com:9000"} },
		func(c *ClickHouseConfig) { c.Addresses = []string{"example.com"} },
		func(c *ClickHouseConfig) { c.Addresses = []string{"example.com:0"} },
		func(c *ClickHouseConfig) { c.Addresses = []string{":9000"} },
		func(c *ClickHouseConfig) { c.Database = "db; DROP DATABASE default" },
		func(c *ClickHouseConfig) { c.Password = "private\nheader" },
		func(c *ClickHouseConfig) { c.TLS = ClickHouseTLSConfig{CAFile: "ca.pem"} },
		func(c *ClickHouseConfig) { c.DialTimeout = 0 },
		func(c *ClickHouseConfig) { c.ReadTimeout = time.Hour },
		func(c *ClickHouseConfig) { c.RequestTimeout = 2 * time.Minute },
		func(c *ClickHouseConfig) { c.MaxConnections = 0 },
		func(c *ClickHouseConfig) { c.MaxIdleConnections = c.MaxConnections + 1 },
		func(c *ClickHouseConfig) { c.ConnectionMaxLifetime = 0 },
		func(c *ClickHouseConfig) { c.Compression = "gzip" },
		func(c *ClickHouseConfig) { c.MigrationTimeout = time.Second },
	} {
		cfg := base
		change(&cfg)
		if err := cfg.Validate(); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("invalid or sensitive validation error: %v", err)
		}
	}
	base.TLS.Enabled = false
	if err := base.ValidateForEnvironment(true); err == nil {
		t.Fatal("production accepted plaintext ClickHouse")
	}
}

func TestClickHouseAddressesRequired(t *testing.T) {
	if err := defaultConfig().ClickHouse.Validate(); err == nil {
		t.Fatal("expected a configuration without addresses to be rejected")
	}
}

// TestClickHouseLogPartition verifies that only the four allowed granularities
// and the empty string (which maps to the weekly default) are accepted.
func TestClickHouseLogPartition(t *testing.T) {
	base := validClickHouse()

	for _, partition := range []LogPartition{
		"", LogPartitionWeekly, LogPartitionDaily, LogPartitionMonthly, LogPartitionYearly,
	} {
		cfg := base
		cfg.LogPartition = partition
		if err := cfg.Validate(); err != nil {
			t.Errorf("partition %q should be valid, got: %v", partition, err)
		}
	}

	cfg := base
	cfg.LogPartition = "hourly"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected unknown partition granularity to be rejected")
	}
}

// TestLogPartitionExpr checks that every granularity produces a non-empty,
// distinct ClickHouse PARTITION BY expression.
func TestLogPartitionExpr(t *testing.T) {
	seen := map[string]LogPartition{}
	for _, p := range []LogPartition{LogPartitionDaily, LogPartitionMonthly, LogPartitionYearly, LogPartitionWeekly} {
		expr := p.PartitionExpr()
		if expr == "" {
			t.Errorf("partition %q returned empty expression", p)
		}
		if prev, ok := seen[expr]; ok {
			t.Errorf("partition %q and %q share the same expression %q", p, prev, expr)
		}
		seen[expr] = p
	}
	if LogPartition("").PartitionExpr() != LogPartitionWeekly.PartitionExpr() {
		t.Errorf("empty partition must default to weekly")
	}
}
