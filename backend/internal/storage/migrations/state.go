package migrations

import "github.com/vanquan3008/tracepilot/db"

type Status struct {
	Version uint
	Target  uint
	Dirty   bool
	Pending []uint
}

// NewStatus derives the target and pending versions from the ordered embedded history.
func NewStatus(history []db.Migration, version uint, dirty bool) Status {
	state := Status{Version: version, Dirty: dirty}
	for _, migration := range history {
		state.Target = migration.Version
		if migration.Version > version {
			state.Pending = append(state.Pending, migration.Version)
		}
	}
	return state
}
