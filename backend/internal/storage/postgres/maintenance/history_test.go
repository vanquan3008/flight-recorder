package maintenance

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// fakeSteps records which steps ran; each returns its fixed count.
func fakeSteps(ran *[]string, counts map[string]int64, failing string) []deleteStep {
	var steps []deleteStep
	for _, name := range []string{"occurrences", "evidence", "incidents"} {
		steps = append(steps, deleteStep{name: name, run: func(context.Context) (int64, error) {
			*ran = append(*ran, name)
			if name == failing {
				return counts[name], errors.New("statement timeout")
			}
			return counts[name], nil
		}})
	}
	return steps
}

func TestDeleteInStepsReturnsAfterAFullBatch(t *testing.T) {
	var ran []string
	deleted, err := deleteInSteps(context.Background(), 10, fakeSteps(&ran, map[string]int64{"occurrences": 10, "evidence": 4, "incidents": 1}, "")...)
	if err != nil || deleted != 10 {
		t.Fatalf("deleted=%d err=%v, want the full occurrence batch", deleted, err)
	}
	// Incidents must not be deleted while their history still has rows left.
	if !slices.Equal(ran, []string{"occurrences"}) {
		t.Fatalf("ran %v, want only occurrences until they are drained", ran)
	}
}

func TestDeleteInStepsContinuesPastShortBatches(t *testing.T) {
	var ran []string
	deleted, err := deleteInSteps(context.Background(), 10, fakeSteps(&ran, map[string]int64{"occurrences": 3, "evidence": 0, "incidents": 2}, "")...)
	if err != nil || deleted != 5 {
		t.Fatalf("deleted=%d err=%v, want 5 rows from all steps", deleted, err)
	}
	if !slices.Equal(ran, []string{"occurrences", "evidence", "incidents"}) {
		t.Fatalf("ran %v, want every step once the earlier ones came back short", ran)
	}
}

func TestDeleteInStepsStopsAtAnErrorAndNamesTheStep(t *testing.T) {
	var ran []string
	deleted, err := deleteInSteps(context.Background(), 10, fakeSteps(&ran, map[string]int64{"occurrences": 2}, "evidence")...)
	if err == nil || err.Error() != "delete expired evidence: statement timeout" {
		t.Fatalf("err = %v, want the failing step named", err)
	}
	if deleted != 2 || !slices.Equal(ran, []string{"occurrences", "evidence"}) {
		t.Fatalf("deleted=%d ran=%v, want the rows removed before the failure and no later step", deleted, ran)
	}
}
