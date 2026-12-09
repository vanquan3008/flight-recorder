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
	params := auth.CreateProjectParams{Slug: scope.ProjectID, Name: "Impostor"}
	if _, _, err := database.CreateProject(ctx, params, "", 0, auth.Actor{}); !errors.Is(err, auth.ErrInvalidIdentity) {
		t.Fatalf("creating a project with a UUID slug: err = %v, want ErrInvalidIdentity", err)
	}
	params.Slug = "impostor-" + scope.ProjectID
	impostor, _, err := database.CreateProject(ctx, params, "", 0, auth.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := database.Pool.Exec(context.Background(), "DELETE FROM projects WHERE id = $1", impostor.ID); err != nil {
			t.Error(err)
		}
	})
	if _, err := database.Pool.Exec(ctx, "UPDATE projects SET slug = $1 WHERE id = $2", scope.ProjectID, impostor.ID); err != nil {
		t.Fatal(err)
	}

	for _, lookup := range []struct{ reference, want string }{
		{scope.ProjectID, scope.ProjectID},   // the ID wins over the impostor's identical slug
		{scope.ProjectSlug, scope.ProjectID}, // an ordinary slug
		{impostor.ID, impostor.ID},           // the impostor is still reachable by its own ID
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
