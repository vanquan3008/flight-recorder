package config

import (
	"os"
	"reflect"
	"testing"
)

func configEnvironment() []string {
	var names []string
	var walk func(reflect.Type, []string)
	walk = func(structType reflect.Type, path []string) {
		for index := range structType.NumField() {
			field := structType.Field(index)
			fieldPath := appendPath(path, configName(field))
			if field.Type.Kind() == reflect.Struct && !reflect.PointerTo(field.Type).Implements(textUnmarshalerType) {
				walk(field.Type, fieldPath)
				continue
			}
			names = append(names, environmentName(fieldPath))
		}
	}
	walk(reflect.TypeFor[Config](), nil)
	return names
}

func clearConfigEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range configEnvironment() {
		originalValue, existed := os.LookupEnv(name)
		if unsetError := os.Unsetenv(name); unsetError != nil {
			t.Fatal(unsetError)
		}
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(name, originalValue)
				return
			}
			_ = os.Unsetenv(name)
		})
	}
}

// validConfig returns a default configuration that passes Validate() with
// all required fields populated (PostgreSQL URL and ClickHouse address).
func validConfig() Config {
	cfg := defaultConfig()
	cfg.Database.URL = "postgres://test"
	cfg.ClickHouse.Addresses, cfg.ClickHouse.TLS.Enabled = []string{"ch.example.com:9440"}, true
	return cfg
}

// setTestEnvironment clears the environment and sets minimal valid variables
// so Load() can succeed without a .env file.
func setTestEnvironment(t *testing.T) {
	t.Helper()
	clearConfigEnvironment(t)
	t.Setenv("TRACEPILOT_DATABASE_URL", "postgres://test")
	t.Setenv("TRACEPILOT_CLICKHOUSE_ADDRESSES", "localhost:9000")
}
