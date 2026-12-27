package logs

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/query"
)

const window = "from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z"

// history serves total logs, newest first, through the same cursor the store uses.
type history struct {
	backend
	total, failAfter int
	pages            []int
	exports          []map[string]any
	recordErr        error
}

func (source *history) ListLogs(_ context.Context, _ string, filter query.LogFilter) ([]query.LogRecord, bool, error) {
	source.pages = append(source.pages, filter.Limit)
	start := 0
	if filter.CursorID != "" {
		_, _ = fmt.Sscanf(filter.CursorID, "log-%d", &start)
		start++
	}
	if source.failAfter > 0 && start >= source.failAfter {
		return nil, false, errors.New("ClickHouse went away")
	}
	end := min(start+filter.Limit, source.total)
	var records []query.LogRecord
	for index := start; index < end; index++ {
		records = append(records, query.LogRecord{EventID: fmt.Sprintf("log-%d", index), OccurredAt: time.Unix(int64(1_800_000_000-index), 0), Body: json.RawMessage(`"line"`)})
	}
	return records, end < source.total, nil
}

func (source *history) RecordExport(_ context.Context, _ string, _ auth.Actor, kind string, detail map[string]any) error {
	detail["kind"] = kind
	source.exports = append(source.exports, detail)
	return source.recordErr
}

// download runs an export through a real connection, where a broken stream is visible.
func download(t *testing.T, source *history, parameters string) (*http.Response, string, error) {
	t.Helper()
	handler := New(source, source, slog.New(slog.DiscardHandler))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.export(w, r, principal) }))
	t.Cleanup(server.Close)
	response, err := http.Get(server.URL + "/?" + parameters)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return response, string(body), err
}

func TestExportReadsEveryPageOnce(t *testing.T) {
	source := &history{total: 2500}
	response, body, err := download(t, source, window)
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("%d %v", response.StatusCode, err)
	}
	seen := map[string]bool{}
	lines := bufio.NewScanner(strings.NewReader(body))
	for lines.Scan() {
		var record query.LogRecord
		if err := json.Unmarshal(lines.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		seen[record.EventID] = true
	}
	if len(seen) != 2500 || strings.Count(body, "\n") != 2500 || len(source.pages) != 3 {
		t.Fatalf("%d distinct logs in %d lines and %v pages", len(seen), strings.Count(body, "\n"), source.pages)
	}
	if len(source.exports) != 1 || source.exports[0]["kind"] != "logs" {
		t.Fatalf("audit entries = %v", source.exports)
	}
}

func TestExportStopsAtItsLimit(t *testing.T) {
	source := &history{total: 5000}
	if _, body, err := download(t, source, window+"&limit=1200"); err != nil || strings.Count(body, "\n") != 1200 {
		t.Fatalf("%d lines, %v", strings.Count(body, "\n"), err)
	}
	if len(source.pages) != 2 || source.pages[1] != 200 {
		t.Fatalf("pages = %v, want the second to ask only for the rest", source.pages)
	}
}

// Part of the logs must never look like all of them.
func TestExportThatFailsMidwayBreaksTheDownload(t *testing.T) {
	response, body, err := download(t, &history{total: 5000, failAfter: 1000}, window)
	if response.StatusCode != http.StatusOK || err == nil {
		t.Fatalf("status %d, %d bytes, error %v; want a broken download", response.StatusCode, len(body), err)
	}
	response, _, err = download(t, &history{total: 5, failAfter: -1, recordErr: errors.New("no audit")}, window)
	if err != nil || response.StatusCode != http.StatusInternalServerError {
		t.Fatalf("an export without an audit entry: status %d, %v", response.StatusCode, err)
	}
}

func TestExportWritesSafeCSV(t *testing.T) {
	source := &backend{rows: []query.LogRecord{
		{EventID: "a", ServiceName: "=HYPERLINK(\"http://evil\")", Body: json.RawMessage(`"two\nlines, quoted \"x\""`), Attributes: json.RawMessage(`{"k":1}`)},
		{EventID: "b", ServiceName: "api", Body: json.RawMessage(`{"nested":true}`)},
	}}
	recorder := httptest.NewRecorder()
	New(source, &history{}, nil).export(recorder, httptest.NewRequest(http.MethodGet, "/?format=csv&search=secret&"+window, nil), principal)
	rows, err := csv.NewReader(recorder.Body).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	if rows[1][2] != `'=HYPERLINK("http://evil")` || rows[1][3] != "two\nlines, quoted \"x\"" || rows[2][3] != `{"nested":true}` {
		t.Fatalf("rows = %q", rows)
	}
}

func TestExportAuditLeavesSearchTextOut(t *testing.T) {
	source := &history{total: 1}
	_, _, _ = download(t, source, window+"&search=ann%40example.com&attr=user.id%3D42")
	entry := fmt.Sprint(source.exports)
	if strings.Contains(entry, "ann@example.com") || strings.Contains(entry, "42") || !strings.Contains(entry, "searched_text:true") {
		t.Fatalf("audit entry = %s", entry)
	}
}

func TestExportRefusesOpenEndedAndMalformedRequests(t *testing.T) {
	for _, parameters := range []string{"", window + "&limit=50001", window + "&limit=0", window + "&format=xlsx"} {
		source := &history{total: 1}
		if response, _, _ := download(t, source, parameters); response.StatusCode != http.StatusBadRequest || len(source.exports) != 0 {
			t.Errorf("%q: status %d, %d audit entries", parameters, response.StatusCode, len(source.exports))
		}
	}
}

func TestExportRouteNeedsARecorder(t *testing.T) {
	if without, with := len(New(&backend{}, nil, nil).Routes()), len(New(&backend{}, &history{}, nil).Routes()); with != without+1 {
		t.Fatalf("%d routes without a recorder, %d with", without, with)
	}
}

// BenchmarkExport streams the largest export; memory per row must not depend on the number of rows kept.
func BenchmarkExport(b *testing.B) {
	for _, format := range []string{"ndjson", "csv"} {
		b.Run(format, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				source := &history{total: 50_000}
				handler := New(source, source, slog.New(slog.DiscardHandler))
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.export(w, r, principal) }))
				response, err := http.Get(server.URL + "/?limit=50000&format=" + format + "&" + window)
				if err != nil {
					b.Fatal(err)
				}
				size, err := io.Copy(io.Discard, response.Body)
				if err != nil {
					b.Fatal(err)
				}
				b.SetBytes(size)
				_ = response.Body.Close()
				server.Close()
			}
		})
	}
}

// A source that panics or loses rows after the first page must break the download like any other failure.
type faulty struct {
	history
	panicAt bool
}

func (source *faulty) ListLogs(ctx context.Context, project string, filter query.LogFilter) ([]query.LogRecord, bool, error) {
	if filter.CursorID == "" {
		return source.history.ListLogs(ctx, project, filter)
	}
	if source.panicAt {
		panic("storage bug")
	}
	return []query.LogRecord{}, true, nil // retention removed the page between the two reads
}

func TestExportNeverEndsCleanlyAfterAPanicOrLostRows(t *testing.T) {
	for name, source := range map[string]*faulty{"panic": {history: history{total: 5000}, panicAt: true}, "lost rows": {history: history{total: 5000}}} {
		handler := New(source, source, slog.New(slog.DiscardHandler))
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() { _ = recover() }() // stands in for the server's panic recovery
			handler.export(w, r, principal)
		}))
		response, err := http.Get(server.URL + "/?" + window)
		if err != nil {
			t.Fatal(err)
		}
		body, readError := io.ReadAll(response.Body)
		_ = response.Body.Close()
		server.Close()
		if readError == nil || strings.Contains(string(body), "INTERNAL_ERROR") {
			t.Errorf("%s: the download ended cleanly after %d bytes", name, len(body))
		}
	}
}

func TestExportQuotesEveryCSVCell(t *testing.T) {
	source := &backend{rows: []query.LogRecord{{EventID: "a", ServiceName: "api", Body: json.RawMessage(`"x;=cmd|' /c calc'!A1;y"`)}}}
	recorder := httptest.NewRecorder()
	New(source, &history{}, nil).export(recorder, httptest.NewRequest(http.MethodGet, "/?format=csv&"+window, nil), principal)
	lines := strings.Split(strings.TrimSpace(recorder.Body.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"x;=cmd|' /c calc'!A1;y"`) || strings.Count(lines[0], `"`) != 2*strings.Count(lines[0], ",")+2 {
		t.Fatalf("csv = %q", lines)
	}
}

func TestExportAuditKeepsFilterValuesShortAndStorable(t *testing.T) {
	source := &history{total: 1}
	_, _, _ = download(t, source, window+"&service="+strings.Repeat("s", 5000)+"%00")
	service, _ := source.exports[0]["service"].(string)
	if len(source.exports) != 1 || len([]rune(service)) > 121 || strings.ContainsRune(service, 0) {
		t.Fatalf("audit entry keeps %d characters of the service filter", len([]rune(service)))
	}
}
