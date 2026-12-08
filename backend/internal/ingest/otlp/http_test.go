package otlp

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"testing"

	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/vanquan3008/tracepilot/internal/config"
)

func TestOTLPHTTPRejectsOversizedBody(t *testing.T) {
	server := NewServer(config.Config{
		Ingestion: config.IngestionConfig{MaxRequestBytes: 4},
	}, nil)
	httpRequest := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader([]byte("12345")))
	httpRequest.Header.Set("Content-Type", "application/x-protobuf")
	responseRecorder := httptest.NewRecorder()
	_, _ = server.decodeHTTP(responseRecorder, httpRequest, &collectortracepb.ExportTraceServiceRequest{})
	if responseRecorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", responseRecorder.Code)
	}
	if responseRecorder.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("content type = %q", responseRecorder.Header().Get("Content-Type"))
	}
	responseStatus := &statuspb.Status{}
	if unmarshalError := proto.Unmarshal(responseRecorder.Body.Bytes(), responseStatus); unmarshalError != nil {
		t.Fatal(unmarshalError)
	}
	if responseStatus.GetMessage() != "OTLP request body too large" {
		t.Fatalf("status message = %q", responseStatus.GetMessage())
	}
}

func TestOTLPHTTPRejectsInvalidGzipWithAPooledReader(t *testing.T) {
	var valid bytes.Buffer
	writer := gzip.NewWriter(&valid)
	if closeError := writer.Close(); closeError != nil {
		t.Fatal(closeError)
	}
	server := NewServer(config.Config{Ingestion: config.IngestionConfig{MaxRequestBytes: 1 << 20}}, nil)
	send := func(body []byte) int {
		request := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/x-protobuf")
		request.Header.Set("Content-Encoding", "gzip")
		response := httptest.NewRecorder()
		_, _ = server.decodeHTTP(response, request, &collectortracepb.ExportTraceServiceRequest{})
		return response.Code
	}
	// The junk fills one read buffer, so a reader retried on the rest would find a valid stream.
	invalid := append(bytes.Repeat([]byte{'x'}, 4096), valid.Bytes()...)
	for range 3 {
		if code := send(valid.Bytes()); code != http.StatusOK {
			t.Fatalf("valid gzip status = %d", code)
		}
		if code := send(invalid); code != http.StatusBadRequest {
			t.Fatalf("invalid gzip status = %d", code)
		}
	}
}

func TestOTLPHTTPJSONErrorsUseJSONStatus(t *testing.T) {
	server := NewServer(config.Config{Ingestion: config.IngestionConfig{MaxRequestBytes: 1024}}, nil)
	httpRequest := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewBufferString("not JSON"))
	httpRequest.Header.Set("Content-Type", "application/json")
	responseRecorder := httptest.NewRecorder()
	_, _ = server.decodeHTTP(responseRecorder, httpRequest, &collectortracepb.ExportTraceServiceRequest{})
	if responseRecorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", responseRecorder.Code)
	}
	if responseRecorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", responseRecorder.Header().Get("Content-Type"))
	}
	responseStatus := &statuspb.Status{}
	if unmarshalError := protojson.Unmarshal(responseRecorder.Body.Bytes(), responseStatus); unmarshalError != nil {
		t.Fatal(unmarshalError)
	}
	if responseStatus.GetMessage() != "invalid OTLP JSON" {
		t.Fatalf("status message = %q", responseStatus.GetMessage())
	}
}
