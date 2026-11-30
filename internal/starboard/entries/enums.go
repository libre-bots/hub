package entries

import (
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

var entryStateToSQL = map[starboardv1.EntryState]sqlc.StarboardEntryState{
	starboardv1.EntryState_ENTRY_STATE_CLAIMED: sqlc.StarboardEntryStateClaimed,
	starboardv1.EntryState_ENTRY_STATE_POSTED:  sqlc.StarboardEntryStatePosted,
	starboardv1.EntryState_ENTRY_STATE_OFF:     sqlc.StarboardEntryStateOff,
}

var entryStateFromSQL = reverse(entryStateToSQL)

func reverse[K, V comparable](m map[K]V) map[V]K {
	out := make(map[V]K, len(m))
	for k, v := range m {
		out[v] = k
	}
	return out
}
