package relay_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/tools/relay"
)

func box(t *testing.T) *relay.Box {
	t.Helper()
	key, err := relay.ParseKey([]byte(relay.NewKey() + "\n"))
	require.NoError(t, err)
	b, err := relay.NewBox(key)
	require.NoError(t, err)
	return b
}

func TestSealedValuesOpenWithTheirName(t *testing.T) {
	b := box(t)
	sealed := b.Seal([]byte("webhook token"), relay.TokenName("abc"))
	require.NotContains(t, string(sealed), "webhook token")

	plain, err := b.Open(sealed, relay.TokenName("abc"))
	require.NoError(t, err)
	require.Equal(t, "webhook token", string(plain))

	again := b.Seal([]byte("webhook token"), relay.TokenName("abc"))
	require.NotEqual(t, sealed, again)
}

func TestSealedValuesDoNotOpenUnderAnotherNameOrKey(t *testing.T) {
	b := box(t)
	sealed := b.Seal([]byte("secret"), relay.SecretName("abc"))

	_, err := b.Open(sealed, relay.SecretName("abd"))
	require.Error(t, err)
	_, err = b.Open(sealed, relay.TokenName("abc"))
	require.Error(t, err)
	_, err = box(t).Open(sealed, relay.SecretName("abc"))
	require.Error(t, err)
	_, err = b.Open(sealed[:5], relay.SecretName("abc"))
	require.Error(t, err)
}

func TestParseKeyNeeds32HexBytes(t *testing.T) {
	for _, content := range []string{"", "abc", strings.Repeat("a", 63), strings.Repeat("g", 64), strings.Repeat("a", 66)} {
		_, err := relay.ParseKey([]byte(content))
		require.Error(t, err, content)
	}
	key, err := relay.ParseKey([]byte("  " + strings.Repeat("0f", 32) + "\n"))
	require.NoError(t, err)
	require.Len(t, key, relay.KeySize)
}
