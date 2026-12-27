package telemetry

import "testing"

func TestSpanTypeUsesProtocolAttributesInsteadOfKindAlone(t *testing.T) {
	for _, test := range []struct {
		name       string
		attributes map[string]any
		kind       int32
		want       EventType
	}{
		{"plain server", nil, 2, EventCustom},
		{"plain client", nil, 3, EventCustom},
		{"HTTP server", map[string]any{"http.request.method": "GET"}, 2, EventHTTPServer},
		{"legacy HTTP client", map[string]any{"http.method": "POST"}, 3, EventHTTPClient},
		{"HTTP internal", map[string]any{"http.route": "/orders"}, 1, EventCustom},
		{"stable database", map[string]any{"db.system.name": "redis"}, 3, EventDatabase},
		{"legacy database", map[string]any{"db.system": "postgresql"}, 3, EventDatabase},
		{"empty database", map[string]any{"db.system": ""}, 3, EventCustom},
		{"RPC server", map[string]any{"rpc.system": "grpc"}, 2, EventRPC},
		{"queue producer", map[string]any{"messaging.system": "kafka"}, 4, EventMessage},
		{"exception", map[string]any{"exception.type": "Timeout", "db.system.name": "redis"}, 3, EventException},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := SpanType(test.attributes, test.kind); got != test.want {
				t.Fatalf("SpanType() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestSpanEndpointMatchesTheSQLDefinition(t *testing.T) {
	for _, test := range []struct {
		name       string
		attributes map[string]any
		spanName   string
		want       string
	}{
		{"route with stable method", map[string]any{"http.route": "/orders/{id}", "http.request.method": "GET", "http.method": "POST"}, "x", "GET /orders/{id}"},
		{"route with legacy method", map[string]any{"http.route": "/orders", "http.request.method": "", "http.method": "POST"}, "x", "POST /orders"},
		{"route without method", map[string]any{"http.route": "/health"}, "x", "/health"},
		{"rpc with service", map[string]any{"rpc.service": "Checkout", "rpc.method": "Pay"}, "x", "Checkout/Pay"},
		{"rpc without service", map[string]any{"rpc.method": "Pay"}, "x", "Pay"},
		{"empty route falls back", map[string]any{"http.route": ""}, "work", "work"},
		{"no name", nil, "", "(unnamed)"},
	} {
		if got := SpanEndpoint(test.attributes, test.spanName); got != test.want {
			t.Errorf("%s: SpanEndpoint = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestSpanRequestFailedOnErrorStatusOrHTTP5xx(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     string
		attributes map[string]any
		want       bool
	}{
		{"error status", "ERROR", nil, true},
		{"stable integer 503", "UNSET", map[string]any{"http.response.status_code": int64(503)}, true},
		{"legacy string 500", "OK", map[string]any{"http.status_code": "500"}, true},
		{"stable code wins over legacy", "UNSET", map[string]any{"http.response.status_code": int64(404), "http.status_code": int64(500)}, false},
		{"empty stable code falls back", "UNSET", map[string]any{"http.response.status_code": "", "http.status_code": int64(502)}, true},
		{"client error", "UNSET", map[string]any{"http.response.status_code": int64(499)}, false},
		{"not three digits", "UNSET", map[string]any{"http.response.status_code": "5000"}, false},
	} {
		if got := SpanRequestFailed(test.status, test.attributes); got != test.want {
			t.Errorf("%s: SpanRequestFailed = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestSpanDependencyNamesDatabasesQueuesAndExternalCalls(t *testing.T) {
	for _, test := range []struct {
		name       string
		attributes map[string]any
		kind       int32
		wantType   string
		wantName   string
	}{
		{"database namespace", map[string]any{"db.system": "postgresql", "db.namespace": "orders", "server.address": "db1"}, 3, "database", "orders"},
		{"database address", map[string]any{"db.system.name": "redis", "server.address": "cache"}, 1, "database", "cache"},
		{"database system only", map[string]any{"db.system": "sqlite"}, 1, "database", "sqlite"},
		{"queue destination", map[string]any{"messaging.system": "kafka", "messaging.destination.name": "orders"}, 4, "queue", "orders"},
		{"queue system only", map[string]any{"messaging.system": "rabbitmq"}, 5, "queue", "rabbitmq"},
		{"client peer service", map[string]any{"peer.service": "payments", "server.address": "10.0.0.1"}, 3, "external", "payments"},
		{"client url", map[string]any{"url.full": "https://user@example.com:8443/x?token=1"}, 3, "external", "example.com"},
		{"client host with port", map[string]any{"http.host": "example.com:8080"}, 3, "external", "example.com"},
		{"client IPv6 host", map[string]any{"http.host": "[::1]:8080", "url.full": "https://other.example"}, 3, "external", "::1"},
		{"client url without host", map[string]any{"url.full": "/orders/1"}, 3, "external", ""},
		{"client malformed url", map[string]any{"url.full": "http://%zz"}, 3, "external", ""},
		{"anonymous client", map[string]any{}, 3, "external", ""},
		{"server span", map[string]any{"http.route": "/x"}, 2, "", ""},
		{"empty database on client", map[string]any{"db.system": "", "peer.service": "api"}, 3, "external", "api"},
		{"nil messaging on server", map[string]any{"messaging.system": nil}, 2, "", ""},
	} {
		gotType, gotName := SpanDependency(test.attributes, test.kind)
		if gotType != test.wantType || gotName != test.wantName {
			t.Errorf("%s: SpanDependency = %q, %q; want %q, %q", test.name, gotType, gotName, test.wantType, test.wantName)
		}
	}
}

func TestAttributeTextFormatsPrimitivesAndObjects(t *testing.T) {
	attrs := map[string]any{
		"str":    "ok",
		"int":    42,
		"int32":  int32(-5),
		"int64":  int64(503),
		"uint":   uint(7),
		"uint32": uint32(8),
		"uint64": uint64(9),
		"bool":   true,
		"float":  1000000.0,
		"nil":    nil,
	}
	for key, want := range map[string]string{
		"str": "ok", "int": "42", "int32": "-5", "int64": "503",
		"uint": "7", "uint32": "8", "uint64": "9", "bool": "true",
		"float": "1000000", "nil": "", "missing": "",
	} {
		if got := attributeText(attrs, key); got != want {
			t.Errorf("attributeText(%q) = %q, want %q", key, got, want)
		}
	}
}
