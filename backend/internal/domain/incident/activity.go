package incident

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const maxNoteLength = 4000

var (
	ErrInvalidNote     = errors.New("a note must be 1-4000 characters of text")
	ErrInvalidAssignee = errors.New("the assignee must be an active member of the project")
)

// Kinds of activity.
const (
	ActivityNote     = "note"
	ActivityAssigned = "assigned"
)

// Person is an account as shown beside an incident.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// Activity is something a person did on an incident, other than changing its status.
type Activity struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Actor is absent once the account is deleted.
	Actor *Person `json:"actor,omitempty"`
	// Assignee is who an "assigned" entry gave the incident to; absent when it took the owner away.
	Assignee  *Person   `json:"assignee,omitempty"`
	Body      string    `json:"body,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// NormalizeNote trims a note and checks that it can be stored.
func NormalizeNote(body string) (string, error) {
	body = strings.TrimSpace(body)
	if length := utf8.RuneCountInString(body); length == 0 || length > maxNoteLength || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return "", ErrInvalidNote
	}
	return body, nil
}
