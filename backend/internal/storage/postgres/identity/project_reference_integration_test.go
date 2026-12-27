package identity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// TestGetProjectPrefersAnIDOverAMatchingSlug covers a slug that spells another project's UUID. New
// projects cannot take one, but a project created before that rule may still have it. Looking a
// project up by its ID must find that project, never the one that borrowed the ID as its slug.
func TestGetProjectPrefersAnIDOverAMatchingSlug(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	_, _, err := database.CreateProject(ctx, auth.CreateProjectParams{Slug: scope.ProjectID, Name: "Impostor"}, "", 0, auth.Actor{})
	if !errors.Is(err, auth.ErrInvalidIdentity) {
		t.Fatalf("creating a UUID slug: got %v, want ErrInvalidIdentity", err)
	}
	// Older rows can still contain a UUID slug even though new projects cannot.
	_, impostor := pgtest.NewScope(t)
	if _, err := database.Pool.Exec(ctx, "UPDATE projects SET slug = $1 WHERE id = $2", scope.ProjectID, impostor.ProjectID); err != nil {
		t.Fatal(err)
	}

	for _, lookup := range []struct{ reference, want string }{
		{scope.ProjectID, scope.ProjectID},   // the ID wins over the impostor's identical slug
		{scope.ProjectSlug, scope.ProjectID}, // an ordinary slug
		{impostor.ProjectID, impostor.ProjectID},
	} {
		project, err := database.GetProject(ctx, lookup.reference)
		if err != nil || project.ID != lookup.want {
			t.Fatalf("GetProject(%q) = %s, %v; want %s", lookup.reference, project.ID, err, lookup.want)
		}
	}
	if _, err := database.GetProject(ctx, "no-such-project"); !errors.Is(err, auth.ErrProjectNotFound) {
		t.Fatalf("unknown slug: err = %v, want ErrProjectNotFound", err)
	}
}
