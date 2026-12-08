package render

import (
	"embed"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	fluent "github.com/hakastein/gofluent"
	"github.com/hakastein/gofluent/localization"
)

const english = "en-US"

//go:embed locales/*/*.ftl
var locales embed.FS

// Texts formats the texts of one language, falling back to another variant of it and then to English.
type Texts struct {
	l *localization.Localization
}

var bundles = sync.OnceValue(func() map[string]*fluent.Bundle {
	out := map[string]*fluent.Bundle{}
	files, _ := fs.Glob(locales, "locales/*/*.ftl")
	for _, file := range files {
		code := path.Base(path.Dir(file))
		source, err := locales.ReadFile(file)
		if err != nil {
			panic(err)
		}
		if out[code] == nil {
			// Isolation marks around arguments would break Discord's Markdown.
			out[code] = fluent.NewBundle(code, fluent.WithUseIsolating(false))
		}
		if err := out[code].AddResource(fluent.NewResource(string(source))); err != nil {
			panic(err)
		}
	}
	return out
})

// Locales returns the language codes that have texts.
func Locales() []string {
	codes := make([]string, 0, len(bundles()))
	for code := range bundles() {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}

// TextsFor returns the texts for a Discord locale such as de or en-US.
func TextsFor(locale string) *Texts {
	all := bundles()
	language, _, _ := strings.Cut(locale, "-")
	var chain []*fluent.Bundle
	if b, ok := all[locale]; ok {
		chain = append(chain, b)
	}
	for _, code := range Locales() {
		other, _, _ := strings.Cut(code, "-")
		if code != locale && code != english && other == language {
			chain = append(chain, all[code])
		}
	}
	if locale != english {
		chain = append(chain, all[english])
	}
	return &Texts{l: localization.New(chain...)}
}

// Text formats the text id with args; a text that is missing everywhere comes back as its id.
func (t *Texts) Text(id string, args map[string]any) string {
	out, _ := t.l.FormatValue(id, args)
	return out
}
