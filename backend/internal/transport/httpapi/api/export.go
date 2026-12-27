package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

const (
	defaultExportRows = 10_000
	maxExportRows     = 50_000
	// exportWriteTimeout bounds how long one page may take to reach a slow client.
	exportWriteTimeout = 30 * time.Second
	// exportBuffer keeps small rows from each costing a write to the socket.
	exportBuffer = 64 << 10
	// maxAuditText is how much of a filter value an audit entry keeps.
	maxAuditText = 120
)

// ExportRecorder records in the audit trail that somebody took data out of the system.
type ExportRecorder interface {
	RecordExport(ctx context.Context, projectID string, actor auth.Actor, kind string, detail map[string]any) error
}

// ExportParameters are the OpenAPI names of the query parameters every export reads.
var ExportParameters = []string{"ExportLimit", "ExportFormat"}

// ExportRequest is what a client asked an export for.
type ExportRequest struct {
	Limit int
	CSV   bool
}

// ParseExport reads limit and format, and removes limit so that list filters can parse the rest.
func ParseExport(values url.Values) (ExportRequest, error) {
	export := ExportRequest{Limit: defaultExportRows}
	if raw := values.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxExportRows {
			return ExportRequest{}, fmt.Errorf("limit must be between 1 and %d", maxExportRows)
		}
		export.Limit = limit
	}
	values.Del("limit")
	switch values.Get("format") {
	case "", "ndjson":
	case "csv":
		export.CSV = true
	default:
		return ExportRequest{}, errors.New("format must be ndjson or csv")
	}
	return export, nil
}

// Format is the export's file extension.
func (export ExportRequest) Format() string {
	if export.CSV {
		return "csv"
	}
	return "ndjson"
}

// ExportSource reads the records of an export page by page.
type ExportSource[T any] struct {
	Name     string // of the file, without its extension
	PageSize int
	// Next returns the records after the last one it returned, and whether more follow.
	Next func(limit int) (records []T, more bool, err error)
	// Columns and Row shape the CSV; NDJSON writes each record as the API returns it.
	Columns []string
	Row     func(T) []string
}

// WriteExport streams an export, holding one page in memory at a time. A failure before the first row
// answers like any other request. A later one breaks the connection, so that a client can never take
// part of the data for all of it.
func WriteExport[T any](errs Errors, responseWriter http.ResponseWriter, request *http.Request, export ExportRequest, source ExportSource[T]) {
	records, more, err := source.Next(min(source.PageSize, export.Limit))
	if err == nil && len(records) == 0 && more {
		err = errNoProgress
	}
	if err != nil {
		errs.Internal(responseWriter, request, "export "+source.Name, err)
		return
	}
	header := responseWriter.Header()
	header.Set("Content-Type", "application/x-ndjson")
	if export.CSV {
		header.Set("Content-Type", "text/csv; charset=utf-8")
	}
	header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.%s"`, source.Name, time.Now().UTC().Format("20060102T150405Z"), export.Format()))
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no")

	controller := http.NewResponseController(responseWriter)
	// From here the answer is a file. Whatever goes wrong, even a panic, must end it as a broken download
	// and never as an error message appended to the rows.
	responseWriter.WriteHeader(http.StatusOK)
	breakOff := func() {
		// The final chunk cannot be sent past the deadline, which leaves the response visibly incomplete.
		_ = controller.SetWriteDeadline(time.Unix(1, 0))
		_ = controller.Flush()
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			breakOff()
			panic(recovered)
		}
	}()
	output := bufio.NewWriterSize(responseWriter, exportBuffer)
	write := rowWriter(output, export.CSV, source)
	written := 0
	for {
		_ = controller.SetWriteDeadline(time.Now().Add(exportWriteTimeout))
		if err = write(records, written == 0); err == nil {
			if err = output.Flush(); err == nil {
				err = controller.Flush()
			}
		}
		written += len(records)
		if err != nil || !more || written >= export.Limit {
			break
		}
		records, more, err = source.Next(min(source.PageSize, export.Limit-written))
		if err == nil && len(records) == 0 {
			// Rows the source just promised are gone, for example to retention. Ending here would pass for complete.
			if more {
				err = errNoProgress
			}
		}
		if err != nil || len(records) == 0 {
			break
		}
	}
	if err != nil {
		breakOff()
		// A client that left needs no report. Everything else does, the export's own time limit included.
		if errs.Logger != nil && !errors.Is(request.Context().Err(), context.Canceled) {
			errs.Logger.ErrorContext(request.Context(), "export stopped early", "export", source.Name, "rows_sent", written, "error", err)
		}
	}
}

var errNoProgress = errors.New("the export source returned no rows but reported more")

func rowWriter[T any](output io.Writer, asCSV bool, source ExportSource[T]) func(records []T, first bool) error {
	if !asCSV {
		encoder := json.NewEncoder(output)
		return func(records []T, _ bool) error {
			for _, record := range records {
				if err := encoder.Encode(record); err != nil {
					return err
				}
			}
			return nil
		}
	}
	// Every cell is quoted. A spreadsheet that splits on another character than the comma, as Excel does
	// with semicolons in many locales, then cannot start a new cell in the middle of log text.
	line := make([]byte, 0, 512)
	writeRow := func(cells []string) error {
		line = line[:0]
		for index, cell := range cells {
			if index > 0 {
				line = append(line, ',')
			}
			line = append(line, '"')
			line = append(line, strings.ReplaceAll(safeCell(cell), `"`, `""`)...)
			line = append(line, '"')
		}
		_, err := output.Write(append(line, '\n'))
		return err
	}
	return func(records []T, first bool) error {
		if first {
			if err := writeRow(source.Columns); err != nil {
				return err
			}
		}
		for _, record := range records {
			if err := writeRow(source.Row(record)); err != nil {
				return err
			}
		}
		return nil
	}
}

// AuditText prepares a filter value for an audit entry: what a caller typed can be megabytes long, and a
// control character would make the entry impossible to store.
func AuditText(value string) string {
	cleaned := strings.Map(func(char rune) rune {
		if char < ' ' || char == 0x7f || char == utf8.RuneError {
			return -1
		}
		return char
	}, value)
	if runes := []rune(cleaned); len(runes) > maxAuditText {
		return string(runes[:maxAuditText]) + "…"
	}
	return cleaned
}

// safeCell keeps a spreadsheet from running exported text as a formula: telemetry is written by
// whoever can reach a monitored service.
func safeCell(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}
	return value
}
