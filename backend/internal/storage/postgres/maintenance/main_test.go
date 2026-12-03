package maintenance_test

import (
	"os"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestMain(tests *testing.M) { os.Exit(pgtest.Run(tests, "maintenance")) }
