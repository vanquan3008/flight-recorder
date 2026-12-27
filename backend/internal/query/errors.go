package query

import "errors"

// ErrResourceLimit means the query exceeded a configured budget. The caller must narrow its query.
var ErrResourceLimit = errors.New("query resource limit exceeded")
