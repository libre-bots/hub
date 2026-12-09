package render

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/tools/relay"
)

func TestEverySupportedActionHasAText(t *testing.T) {
	texts := map[string]map[string]string{
		"pull_request": pullRequestTexts,
		"issues":       issueTexts,
		"release":      releaseTexts,
	}
	for event, kind := range relay.Events {
		if table, ok := texts[event]; ok {
			require.ElementsMatch(t, kind.Actions, slices.Collect(maps.Keys(table)), event)
		}
		_, err := Parse(event, []byte(`{}`))
		require.NoError(t, err, event)
	}
	require.Equal(t, []string{"completed"}, relay.Events["workflow_run"].Actions)
	require.Empty(t, relay.Events["push"].Actions)
}
