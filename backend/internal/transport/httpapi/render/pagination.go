package render

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// PageCursor identifies a pagination position by timestamp and record ID.
type PageCursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

func ParsePageSize(value string) (int, error) {
	if value == "" {
		return DefaultPageSize, nil
	}
	limit, parseError := strconv.Atoi(value)
	if parseError != nil || limit < 1 || limit > MaxPageSize {
		return 0, errors.New("limit must be between 1 and 100")
	}
	return limit, nil
}

func ParsePagination(request *http.Request, validID func(string) bool) (int, PageCursor, error) {
	limit, parseError := ParsePageSize(request.URL.Query().Get("limit"))
	if parseError != nil {
		return 0, PageCursor{}, parseError
	}
	cursor, parseError := ParsePageCursor(request.URL.Query().Get("cursor"), validID)
	if parseError != nil {
		return 0, PageCursor{}, parseError
	}
	return limit, cursor, nil
}

func ParsePageCursor(value string, validID func(string) bool) (PageCursor, error) {
	cursor, parseError := DecodeCursor(value)
	if parseError != nil {
		return PageCursor{}, parseError
	}
	if cursor.ID != "" && validID != nil && !validID(cursor.ID) {
		return PageCursor{}, errors.New("cursor is invalid")
	}
	return cursor, nil
}

func DecodeCursor(value string) (PageCursor, error) {
	if value == "" {
		return PageCursor{}, nil
	}
	decoded, decodeError := base64.RawURLEncoding.DecodeString(value)
	if decodeError != nil {
		return PageCursor{}, errors.New("cursor is invalid")
	}
	var cursor PageCursor
	if jsonError := json.Unmarshal(decoded, &cursor); jsonError != nil || cursor.At.IsZero() || cursor.ID == "" {
		return PageCursor{}, errors.New("cursor is invalid")
	}
	return cursor, nil
}

func EncodeCursor(cursor PageCursor) string {
	encoded, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func PageResponse[T any](items []T, limit int, cursor func(T) PageCursor) map[string]any {
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	if items == nil {
		items = []T{}
	}
	response := map[string]any{"data": items}
	if hasMore {
		response["next_cursor"] = EncodeCursor(cursor(items[len(items)-1]))
	}
	return response
}

func WritePage[T any](w http.ResponseWriter, items []T, limit int, cursor func(T) PageCursor) {
	WriteJSON(w, http.StatusOK, PageResponse(items, limit, cursor))
}

func ValidateTimeRange(from, to time.Time) error {
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return errors.New("from must not be after to")
	}
	return nil
}

func ParseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	parsed, parseError := time.Parse(time.RFC3339Nano, value)
	if parseError != nil {
		return time.Time{}, errors.New("time filters must use RFC3339")
	}
	return parsed, nil
}

func ParseTimeRange(values url.Values) (from, to time.Time, err error) {
	if from, err = ParseTime(values.Get("from")); err != nil {
		return from, to, err
	}
	if to, err = ParseTime(values.Get("to")); err != nil {
		return from, to, err
	}
	return from, to, ValidateTimeRange(from, to)
}

// DefaultWindow bounds open-ended list queries to avoid full-environment scans.
const DefaultWindow = time.Hour

// WindowStart computes the bounded start time stepping backwards from to, before, or now.
func WindowStart(to, before, now time.Time) time.Time {
	end := now
	switch {
	case !to.IsZero():
		end = to
	case !before.IsZero():
		end = before
	}
	return end.Add(-DefaultWindow)
}

func ParseDurationNanos(value string) (*int64, error) {
	if value == "" {
		return nil, nil
	}
	duration, parseError := time.ParseDuration(value)
	if parseError != nil || duration < 0 || duration > 24*time.Hour {
		return nil, errors.New("duration filters must use a non-negative value up to 24h (for example 250ms)")
	}
	nanos := duration.Nanoseconds()
	return &nanos, nil
}

func ValidHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	_, decodeError := hex.DecodeString(value)
	return decodeError == nil
}

func RequireUUID(w http.ResponseWriter, value string) bool {
	if telemetry.ValidUUID(value) {
		return true
	}
	WriteAPIError(w, http.StatusBadRequest, "INVALID_PATH", "path identifier must be a UUID")
	return false
}

func ValidTraceID(value string) bool { return ValidHex(value, 32) }

func ValidSpanID(value string) bool { return ValidHex(value, 16) }

func PathTraceID(w http.ResponseWriter, request *http.Request) (string, bool) {
	traceID := strings.ToLower(request.PathValue("traceID"))
	if ValidTraceID(traceID) {
		return traceID, true
	}
	WriteAPIError(w, http.StatusBadRequest, "INVALID_PATH", "trace identifier must be 16 bytes of hexadecimal")
	return "", false
}

func QueryTraceID(values url.Values) (string, error) {
	return queryHex(values, "traceId", ValidTraceID, "traceId must be 16 bytes of hexadecimal")
}

func QuerySpanID(values url.Values) (string, error) {
	return queryHex(values, "spanId", ValidSpanID, "spanId must be 8 bytes of hexadecimal")
}

func queryHex(values url.Values, key string, valid func(string) bool, message string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(values.Get(key)))
	if value != "" && !valid(value) {
		return "", errors.New(message)
	}
	return value, nil
}
