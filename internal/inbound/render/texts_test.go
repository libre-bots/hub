package render_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hakastein/gofluent/syntax"
	"github.com/hakastein/gofluent/syntax/ast"
	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/inbound/render"
)

func TestEveryLanguageHasEveryText(t *testing.T) {
	keys := map[string][]string{}
	err := filepath.WalkDir("locales", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		source, err := os.ReadFile(path)
		require.NoError(t, err)
		code := filepath.Base(filepath.Dir(path))
		for _, entry := range syntax.NewParser().Parse(string(source)).Body {
			switch e := entry.(type) {
			case *ast.Junk:
				t.Errorf("%s: cannot parse %q", path, e.Content)
			case *ast.Message:
				keys[code] = append(keys[code], e.ID.Name)
			}
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, []string{"de", "en-US"}, render.Locales())
	slices.Sort(keys["en-US"])
	slices.Sort(keys["de"])
	require.NotEmpty(t, keys["en-US"])
	require.Equal(t, keys["en-US"], keys["de"])
}

func TestTextsFollowTheGuildsLanguage(t *testing.T) {
	p, err := render.ParsePing(fixture(t, "ping"))
	require.NoError(t, err)
	german := show(t, p.Render(render.TextsFor("de")))
	require.True(t, strings.HasPrefix(german.texts[0], "Verbunden mit "), german.texts[0])
	require.Equal(t, "Auf GitHub öffnen", german.label)

	for _, locale := range []string{"en-GB", "fr", "", "xx-YY"} {
		s := show(t, p.Render(render.TextsFor(locale)))
		require.True(t, strings.HasPrefix(s.texts[0], "Connected to "), locale)
	}
}

func TestGermanPlurals(t *testing.T) {
	de := render.TextsFor("de")
	args := map[string]any{"user": "a", "branch": "b", "repo": "c"}
	args["count"] = 1
	require.Equal(t, "a hat einen Commit nach b in c gepusht", de.Text("github-push", args))
	args["count"] = 3
	require.Equal(t, "a hat 3 Commits nach b in c gepusht", de.Text("github-push", args))
}
