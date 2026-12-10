// Package render turns GitHub webhook payloads into Discord messages built from Components V2.
package render

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/libre-bots/hub/internal/tools/relay"
)

const openOnGitHub = "Open on GitHub"

const (
	accentColor   = 0xCEDA84
	componentsV2  = 1 << 15
	maxURL        = 512
	maxBody       = 600
	maxBodyLines  = 10
	maxTitle      = 200
	maxButtonText = 80
	maxText       = 4000

	typeActionRow   = 1
	typeButton      = 2
	typeTextDisplay = 10
	typeContainer   = 17
	styleLink       = 5
)

// Message is the body of a Discord webhook execution.
type Message struct {
	Flags           int             `json:"flags"`
	AllowedMentions AllowedMentions `json:"allowed_mentions"`
	Components      []Component     `json:"components"`
}

// AllowedMentions with an empty Parse list lets no mention ping anyone.
type AllowedMentions struct {
	Parse []string `json:"parse"`
}

type Component struct {
	Type        int         `json:"type"`
	AccentColor int         `json:"accent_color,omitempty"`
	Components  []Component `json:"components,omitempty"`
	Content     string      `json:"content,omitempty"`
	Style       int         `json:"style,omitempty"`
	Label       string      `json:"label,omitempty"`
	URL         string      `json:"url,omitempty"`
}

// Facts are what a connection's filters look at.
type Facts struct {
	// Action is GitHub's action, empty for events without one.
	Action string
	// Concludes tells whether the event type has conclusions; Conclusion is empty until there is one.
	Concludes  bool
	Conclusion string
	// Branch is the pushed branch, a pull request's base branch or a workflow run's branch; empty when the event has none.
	Branch        string
	DefaultBranch string
	// Tag is true for a push of a tag.
	Tag bool
	// Repository is the repository's name without the owner.
	Repository string
	// Labelled tells whether the event type carries labels; Labels are its labels.
	Labelled bool
	Labels   []string
	// Sender is the login of the user who caused the event.
	Sender string
}

// Event is a parsed GitHub event this version can render.
type Event interface {
	Facts() Facts
	Render() Message
}

// Parse reads a GitHub event by its X-GitHub-Event name. It returns nil for events and actions it does not render.
func Parse(name string, payload []byte) (Event, error) {
	var event Event
	switch name {
	case "push":
		event = &pushEvent{}
	case "pull_request":
		event = &pullRequestEvent{}
	case "issues":
		event = &issuesEvent{}
	case "release":
		event = &releaseEvent{}
	case "workflow_run":
		event = &workflowRunEvent{}
	default:
		return nil, nil
	}
	if err := json.Unmarshal(payload, event); err != nil {
		return nil, err
	}
	if action := event.Facts().Action; action != "" && !slices.Contains(relay.Events[name].Actions, action) {
		return nil, nil
	}
	return event, nil
}

type user struct {
	Login string `json:"login"`
}

type label struct {
	Name string `json:"name"`
}

type repository struct {
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	HTMLURL       string `json:"html_url"`
	DefaultBranch string `json:"default_branch"`
}

func labelNames(labels []label) []string {
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = l.Name
	}
	return names
}

func message(header, body, buttonLabel, buttonURL string) Message {
	header = cut(header, maxText)
	parts := []Component{{Type: typeTextDisplay, Content: header}}
	if room := maxText - utf8.RuneCountInString(header); body != "" && room > 1 {
		parts = append(parts, Component{Type: typeTextDisplay, Content: cut(body, room)})
	}
	if link := safeURL(buttonURL); link != "" {
		parts = append(parts, Component{Type: typeActionRow, Components: []Component{
			{Type: typeButton, Style: styleLink, Label: cut(buttonLabel, maxButtonText), URL: link},
		}})
	}
	return Message{
		Flags:           componentsV2,
		AllowedMentions: AllowedMentions{Parse: []string{}},
		Components:      []Component{{Type: typeContainer, AccentColor: accentColor, Components: parts}},
	}
}

func bold(s string) string {
	return "**" + escape(s) + "**"
}

func link(text, url string) string {
	if u := safeURL(url); u != "" {
		return "[" + escape(text) + "](" + u + ")"
	}
	return escape(text)
}

// code shows a branch or tag name as inline code, where Markdown escapes would show literally.
func code(s string) string {
	return "`" + strings.ReplaceAll(cut(s, maxTitle), "`", "'") + "`"
}

func safeURL(raw string) string {
	if len(raw) > maxURL || strings.ContainsAny(raw, " ()<>\n") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil {
		return ""
	}
	return raw
}

var markdown = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`,
	"<", `\<`,
)

// escape keeps user text inside a line from being read as Markdown.
func escape(s string) string {
	return markdown.Replace(s)
}

// escapeLines also escapes the marks that start headings, lists and quotes.
func escapeLines(s string) string {
	lines := strings.Split(escape(s), "\n")
	for i, line := range lines {
		rest := strings.TrimLeft(line, " ")
		if rest != "" && strings.ContainsRune("#->", rune(rest[0])) {
			lines[i] = line[:len(line)-len(rest)] + `\` + rest
		}
	}
	return strings.Join(lines, "\n")
}

var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)

// excerpt returns the start of a user's Markdown text, escaped, or "" when it is empty.
func excerpt(text string) string {
	text = strings.TrimSpace(htmlComment.ReplaceAllString(strings.ReplaceAll(text, "\r\n", "\n"), ""))
	lines := strings.Split(text, "\n")
	if len(lines) > maxBodyLines {
		text = strings.Join(lines[:maxBodyLines], "\n") + "…"
	}
	return escapeLines(cut(text, maxBody))
}

func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimRight(string(runes[:max-1]), " \n") + "…"
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}
