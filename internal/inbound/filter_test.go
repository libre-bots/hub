package inbound

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/inbound/render"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func TestTheDefaultsDeliverTheAgreedEvents(t *testing.T) {
	f := relay.DefaultFilters()
	push := render.Facts{Branch: "main", DefaultBranch: "main", Repository: "hub", Sender: "a"}
	require.True(t, passes(f, "push", push))
	push.Branch = "feature"
	require.False(t, passes(f, "push", push))
	require.False(t, passes(f, "push", render.Facts{Tag: true, DefaultBranch: "main"}))

	for _, action := range []string{"opened", "closed"} {
		require.True(t, passes(f, "pull_request", render.Facts{Action: action, Branch: "dev"}), action)
		require.True(t, passes(f, "issues", render.Facts{Action: action}), action)
	}
	require.False(t, passes(f, "pull_request", render.Facts{Action: "reopened"}))
	require.False(t, passes(f, "issues", render.Facts{Action: "edited"}))
	require.True(t, passes(f, "release", render.Facts{Action: "published"}))
	require.False(t, passes(f, "release", render.Facts{Action: "created"}))
	require.True(t, passes(f, "workflow_run", render.Facts{Action: "completed", Concludes: true, Conclusion: "failure"}))
	require.False(t, passes(f, "workflow_run", render.Facts{Action: "completed", Concludes: true, Conclusion: "success"}))
	require.False(t, passes(f, "workflow_run", render.Facts{Action: "requested", Concludes: true}))
	require.False(t, passes(f, "star", render.Facts{Action: "created"}))
}

func TestEventsAndActions(t *testing.T) {
	f := relay.Filters{Events: []relay.EventFilter{{Event: "issues"}, {Event: "pull_request", Actions: []string{"edited"}}}}
	require.True(t, passes(f, "issues", render.Facts{Action: "pinned"}))
	require.True(t, passes(f, "pull_request", render.Facts{Action: "edited"}))
	require.False(t, passes(f, "pull_request", render.Facts{Action: "opened"}))
	require.False(t, passes(f, "release", render.Facts{Action: "published"}))
}

func TestBranches(t *testing.T) {
	f := relay.Filters{Events: []relay.EventFilter{{Event: "push"}, {Event: "pull_request"}, {Event: "issues"}}, Branches: []string{"main", "release/*"}}
	for branch, want := range map[string]bool{"main": true, "release/1.0": true, "release/a/b": true, "Main": false, "dev": false, "mainline": false} {
		require.Equal(t, want, passes(f, "push", render.Facts{Branch: branch, DefaultBranch: "dev"}), branch)
		require.Equal(t, want, passes(f, "pull_request", render.Facts{Branch: branch}), branch)
	}
	require.True(t, passes(f, "issues", render.Facts{}))
	require.False(t, passes(f, "push", render.Facts{Tag: true}))
}

func TestRepositories(t *testing.T) {
	f := relay.Filters{Events: []relay.EventFilter{{Event: "issues"}}, Repositories: []string{"hub", "bot-*"}}
	for repo, want := range map[string]bool{"hub": true, "HUB": true, "bot-tools": true, "web": false, "hubs": false} {
		require.Equal(t, want, passes(f, "issues", render.Facts{Repository: repo}), repo)
	}
}

func TestLabels(t *testing.T) {
	f := relay.Filters{Events: []relay.EventFilter{{Event: "issues"}, {Event: "release"}}, Labels: []string{"bug", "area:*"}}
	require.True(t, passes(f, "issues", render.Facts{Labelled: true, Labels: []string{"docs", "Bug"}}))
	require.True(t, passes(f, "issues", render.Facts{Labelled: true, Labels: []string{"area:web"}}))
	require.False(t, passes(f, "issues", render.Facts{Labelled: true, Labels: []string{"docs"}}))
	require.False(t, passes(f, "issues", render.Facts{Labelled: true}))
	require.True(t, passes(f, "release", render.Facts{}))
}

func TestIgnoredUsers(t *testing.T) {
	f := relay.Filters{Events: []relay.EventFilter{{Event: "issues"}}, IgnoredUsers: []string{"*[bot]", "Octocat"}}
	for sender, want := range map[string]bool{"renovate[bot]": false, "octocat": false, "codertocat": true, "": true} {
		require.Equal(t, want, passes(f, "issues", render.Facts{Sender: sender}), sender)
	}
}

func TestPatterns(t *testing.T) {
	for _, tt := range []struct {
		pattern, s string
		want       bool
	}{
		{"", "", true},
		{"*", "", true},
		{"*", "anything/at/all", true},
		{"a?c", "abc", true},
		{"a?c", "ac", false},
		{"a*b*c", "a-x-b-y-c", true},
		{"a*b*c", "a-x-c-y-b", false},
		{"*.md", "docs/readme.md", true},
		{"ä*", "äöü", true},
		{"**x", "yyx", true},
		{"x", "*", false},
	} {
		require.Equal(t, tt.want, match([]rune(tt.pattern), []rune(tt.s)), "%q %q", tt.pattern, tt.s)
	}
}
