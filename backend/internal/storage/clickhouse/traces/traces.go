package traces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// spanBlockRows keeps one block of large spans small while a trace page is streamed.
const spanBlockRows = 100

// traceSummaryLookaround bounds the summary of a page's traces to their spans
// that started within an hour of the matching window.
const traceSummaryLookaround = time.Hour

type traceSummaryRow struct {
	TraceID       string    `ch:"id"`
	StartedAt     time.Time `ch:"trace_started"`
	EndedAt       time.Time `ch:"trace_ended"`
	CursorAt      time.Time `ch:"cursor_at"`
	DurationNanos int64     `ch:"duration_nanos"`
	RootService   string    `ch:"root_service"`
	RootOperation string    `ch:"root_operation"`
	SpanCount     int64     `ch:"span_count"`
	ErrorCount    int64     `ch:"error_count"`
}

type tracePageRow struct {
	TraceID   string    `ch:"trace_id"`
	LastMatch time.Time `ch:"last_match"`
}

// ListTraces returns up to Limit+1 traces ordered by their latest matching span.
// Without a test of the whole trace (duration or status) the page is chosen from
// matching spans first and only its traces are summarized; such a test needs
// every match summarized.
func (store *Traces) ListTraces(ctx context.Context, projectID string, filter query.TraceFilter) ([]query.TraceSummary, error) {
	if filter.Limit < 1 || filter.Limit > 1000 {
		return nil, errors.New("trace limit must be between 1 and 1000")
	}
	where, parameters, err := client.Scope(projectID, filter.EnvironmentID)
	if err != nil {
		return nil, err
	}
	matching := client.AddTime(append([]string{}, where...), parameters, "started_at", "from", ">=", client.MaxTime(filter.From, filter.Since))
	matching = client.AddTime(matching, parameters, "started_at", "to", "<=", filter.To)
	matching = client.AddEquals(matching, parameters, [3]string{"service_name", "service", filter.Service},
		[3]string{"span_name", "operation", filter.Operation}, [3]string{"trace_id", "trace", filter.TraceID})
	matching = append(matching, attributeConditions(filter.Attributes, parameters)...)
	cursorHaving := ""
	if !filter.Before.IsZero() {
		cursorHaving = "HAVING (last_match, trace_id) < ({before:DateTime64(9, 'UTC')}, {cursor:String})"
		parameters["before"], parameters["cursor"] = client.Time(filter.Before), filter.CursorID
	}
	page := fmt.Sprintf(traceMatchesSQL, strings.Join(matching, " AND "), cursorHaving)
	parameters["limit"] = strconv.Itoa(filter.Limit + 1)
	summaryWhere := []string{"s.project_id = {project:UUID}", "s.environment_id = {environment:UUID}"}
	summaryFrom := filter.Since
	if !filter.From.IsZero() {
		summaryFrom = client.MaxTime(summaryFrom, filter.From.Add(-traceSummaryLookaround))
	}
	summaryWhere = client.AddTime(summaryWhere, parameters, "s.started_at", "summary_from", ">=", summaryFrom)
	if !filter.To.IsZero() {
		summaryWhere = client.AddTime(summaryWhere, parameters, "s.started_at", "summary_to", "<=", filter.To.Add(traceSummaryLookaround))
	}
	having := wholeTraceConditions(filter, parameters)
	if len(having) == 0 {
		return store.summarizeTracePage(ctx, fmt.Sprintf(traceMatchPageSQL, page, client.FinalSettings), summaryWhere, parameters)
	}
	rows, err := client.QueryRows[traceSummaryRow](ctx, store.client, fmt.Sprintf(tracesByDurationSQL, traceSummaryColumns, page, strings.Join(summaryWhere, " AND "), strings.Join(having, " AND "), client.FinalSettings), parameters)
	if err != nil {
		return nil, err
	}
	return traceSummaries(rows), nil
}

// attributeConditions match spans that carry each attribute themselves or on their resource. Bloom
// filter indexes on the keys and values of both maps let ClickHouse skip the granules without them.
func attributeConditions(attributes []query.Attribute, parameters map[string]string) []string {
	conditions := make([]string, 0, len(attributes))
	for index, attribute := range attributes {
		key, value := "attribute_key_"+strconv.Itoa(index), "attribute_value_"+strconv.Itoa(index)
		parameters[key], parameters[value] = attribute.Key, attribute.Value
		conditions = append(conditions, fmt.Sprintf(
			"(span_attributes[{%[1]s:String}] = {%[2]s:String} OR resource_attributes[{%[1]s:String}] = {%[2]s:String})", key, value))
	}
	return conditions
}

// wholeTraceConditions test a trace summary, for the filters that depend on all of a trace's spans.
func wholeTraceConditions(filter query.TraceFilter, parameters map[string]string) []string {
	conditions := []string{}
	if filter.MinDurationNs != nil {
		conditions = append(conditions, "duration_nanos >= {min_duration:Int64}")
		parameters["min_duration"] = strconv.FormatInt(*filter.MinDurationNs, 10)
	}
	if filter.MaxDurationNs != nil {
		conditions = append(conditions, "duration_nanos <= {max_duration:Int64}")
		parameters["max_duration"] = strconv.FormatInt(*filter.MaxDurationNs, 10)
	}
	switch filter.Status {
	case query.TraceStatusError:
		conditions = append(conditions, "error_count > 0")
	case query.TraceStatusOK:
		conditions = append(conditions, "error_count = 0")
	}
	return conditions
}

func (store *Traces) summarizeTracePage(ctx context.Context, page string, summaryWhere []string, parameters map[string]string) ([]query.TraceSummary, error) {
	matches, err := client.QueryRows[tracePageRow](ctx, store.client, page, parameters)
	if err != nil || len(matches) == 0 {
		return []query.TraceSummary{}, err
	}
	ids := make([]string, len(matches))
	lastMatch := make(map[string]time.Time, len(matches))
	for index, match := range matches {
		ids[index], lastMatch[match.TraceID] = match.TraceID, match.LastMatch
	}
	summaryWhere = append(summaryWhere, client.InStrings("s.trace_id", "trace_", ids, parameters))
	rows, err := client.QueryRows[traceSummaryRow](ctx, store.client, fmt.Sprintf(traceSummariesSQL, traceSummaryColumns, strings.Join(summaryWhere, " AND "), client.FinalSettings), parameters)
	if err != nil {
		return nil, err
	}
	for index := range rows {
		rows[index].CursorAt = lastMatch[rows[index].TraceID]
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CursorAt.Equal(rows[j].CursorAt) {
			return rows[i].CursorAt.After(rows[j].CursorAt)
		}
		return rows[i].TraceID > rows[j].TraceID
	})
	return traceSummaries(rows), nil
}

func traceSummaries(rows []traceSummaryRow) []query.TraceSummary {
	traces := make([]query.TraceSummary, 0, len(rows))
	for _, row := range rows {
		traces = append(traces, query.TraceSummary{
			TraceID: row.TraceID, StartedAt: row.StartedAt, EndedAt: row.EndedAt, CursorAt: row.CursorAt,
			DurationNanos: row.DurationNanos, RootService: row.RootService, RootOperation: row.RootOperation, SpanCount: int(row.SpanCount), ErrorCount: int(row.ErrorCount),
		})
	}
	return traces
}

type traceBounds struct {
	First time.Time `ch:"first_started"`
	Last  time.Time `ch:"last_ended"`
}

// GetTrace returns one page of a trace's spans, oldest first, and whether more
// follow. The trace index bounds the read to the trace's own time range.
func (store *Traces) GetTrace(ctx context.Context, projectID, environmentID, traceID string, page query.SpanPage) ([]query.SpanRecord, bool, error) {
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return nil, false, err
	}
	where = append(where, "trace_id = {trace:String}")
	parameters["trace"] = traceID
	bounds, err := client.QueryRows[traceBounds](ctx, store.client, fmt.Sprintf(traceBoundsSQL, strings.Join(where, " AND ")), parameters)
	if err != nil || len(bounds) == 0 {
		return nil, false, err
	}
	where = client.AddTime(where, parameters, "started_at", "first", ">=", client.MaxTime(bounds[0].First, page.Since))
	where = client.AddTime(where, parameters, "started_at", "last", "<=", bounds[0].Last)
	if !page.AfterStartedAt.IsZero() {
		where = append(where, "(started_at, toString(event_id)) > ({after:DateTime64(9, 'UTC')}, {after_id:String})")
		parameters["after"], parameters["after_id"] = client.Time(page.AfterStartedAt), page.AfterEventID
	}
	parameters["limit"] = strconv.Itoa(page.Limit + 1)
	rows, err := store.client.Query(ctx, fmt.Sprintf(traceSpansSQL, SpanColumns, strings.Join(where, " AND "), client.FinalSettings),
		parameters, client.Settings{"max_block_size": spanBlockRows})
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	return readSpanPage(rows, page)
}

func readSpanPage(rows *client.Rows, page query.SpanPage) ([]query.SpanRecord, bool, error) {
	// Check only the next row to decide whether a cursor is needed. Cap the bytes read
	// independently of the smaller budget for attributes in the returned page.
	spans := make([]query.SpanRecord, 0, page.Limit)
	var size, read int64
	for rows.Next() {
		if len(spans) == page.Limit {
			return spans, true, nil
		}
		var row storedSpan
		if err := rows.Scan(&row); err != nil {
			return nil, false, err
		}
		if read += row.bytes(); read > client.MaxResultBytes {
			return nil, false, client.ErrResultTooLarge
		}
		record, err := row.record()
		if err != nil {
			return nil, false, err
		}
		size += int64(len(record.ResourceAttributes) + len(record.ScopeAttributes) + len(record.Attributes) + len(record.Events) + len(record.Links))
		if len(spans) > 0 && page.MaxBytes > 0 && size > page.MaxBytes {
			return spans, true, nil
		}
		spans = append(spans, record)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return spans, false, nil
}

// bytes approximates the memory the variable-length values of a span hold.
func (row storedSpan) bytes() int64 {
	size := len(row.SpanName) + len(row.StatusMessage) + len(row.TraceState) + len(row.SpanEvents) + len(row.SpanLinks) +
		len(row.ServiceName) + len(row.Endpoint) + len(row.DependencyName)
	for _, attributes := range []map[string]string{row.ResourceAttributes, row.ScopeAttributes, row.SpanAttributes} {
		for key, value := range attributes {
			size += len(key) + len(value)
		}
	}
	return int64(size)
}

func (row storedSpan) record() (query.SpanRecord, error) {
	if !json.Valid([]byte(row.SpanEvents)) || !json.Valid([]byte(row.SpanLinks)) {
		return query.SpanRecord{}, errors.New("invalid JSON in stored span")
	}
	return query.SpanRecord{
		EventID: row.EventID, TraceID: row.TraceID, SpanID: row.SpanID, ParentSpanID: row.ParentSpanID, TraceState: row.TraceState,
		Name: row.SpanName, Kind: row.SpanKind, StartedAt: row.StartedAt, EndedAt: row.EndedAt, DurationNanos: row.DurationNanos,
		StatusCode: row.StatusCode, StatusMessage: row.StatusMessage, Flags: int64(row.Flags),
		ServiceName: row.ServiceName, ServiceVersion: row.ServiceVersion, ResourceSchemaURL: row.ResourceSchemaURL,
		ResourceAttributes: client.AttributeJSON(row.ResourceAttributes), ScopeName: row.ScopeName, ScopeVersion: row.ScopeVersion,
		ScopeSchemaURL: row.ScopeSchemaURL, ScopeAttributes: client.AttributeJSON(row.ScopeAttributes), Attributes: client.AttributeJSON(row.SpanAttributes),
		Events: json.RawMessage(row.SpanEvents), Links: json.RawMessage(row.SpanLinks),
		DroppedAttributesCount: row.DroppedAttributesCount, DroppedEventsCount: row.DroppedEventsCount, DroppedLinksCount: row.DroppedLinksCount,
	}, nil
}
