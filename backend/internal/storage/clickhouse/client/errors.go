package client

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/vanquan3008/tracepilot/internal/query"
)

var (
	// ErrResultTooLarge reports a result over MaxResultBytes. Results are never silently truncated.
	ErrResultTooLarge = errors.New("ClickHouse result exceeds 32 MiB; narrow the query")
	// ErrInsertUnconfirmed reports an insert the server did not confirm. The rows may or may not be
	// stored, so only a caller whose writes deduplicate may send them again.
	ErrInsertUnconfirmed = errors.New("ClickHouse did not confirm the insert")
)

// Server exception codes with a meaning of their own to the application.
const (
	codeTooManyRows        = 158
	codeUnknownDatabase    = 81
	codeTooManyBytes       = 307
	codeTooManyRowsOrBytes = 396
)

// ServerError is a ClickHouse exception reduced to its code (for example 241 for memory, 159 for
// timeout, 516 for authentication). The server's message is dropped: it may quote telemetry or SQL.
type ServerError struct{ Code int32 }

func (serverError *ServerError) Error() string {
	return fmt.Sprintf("ClickHouse exception code %d", serverError.Code)
}

// IsUnknownDatabase reports that the configured database does not exist.
func IsUnknownDatabase(err error) bool {
	var serverError *ServerError
	return errors.As(err, &serverError) && serverError.Code == codeUnknownDatabase
}

// safeError reduces a driver failure to its cause, keeping addresses, credentials, statements and
// telemetry out of logs. Context cancellation and deadlines keep their identity.
func safeError(ctx context.Context, err error, message string) error {
	if contextError := ctx.Err(); contextError != nil {
		return contextError
	}
	var exception *clickhouse.Exception
	if errors.As(err, &exception) {
		switch exception.Code {
		case codeTooManyRows, codeTooManyBytes, codeTooManyRowsOrBytes:
			return fmt.Errorf("%w: %w: %w", query.ErrResourceLimit, ErrResultTooLarge, &ServerError{Code: exception.Code})
		case 241: // MEMORY_LIMIT_EXCEEDED
			return fmt.Errorf("%w: %w", query.ErrResourceLimit, &ServerError{Code: exception.Code})
		case 159: // TIMEOUT_EXCEEDED
			return fmt.Errorf("%w: %w", context.DeadlineExceeded, &ServerError{Code: exception.Code})
		}
		return fmt.Errorf("%s: %w", message, &ServerError{Code: exception.Code})
	}
	var networkError net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, clickhouse.ErrAcquireConnTimeout):
		return context.DeadlineExceeded
	case errors.As(err, &networkError):
		if networkError.Timeout() {
			return context.DeadlineExceeded
		}
		return fmt.Errorf("%s: connection failed", message)
	}
	return errors.New(message)
}
