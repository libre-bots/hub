package render_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/inbound/render"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	payload, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	require.NoError(t, err)
	return payload
}

// changed returns the fixture with change applied to its decoded JSON.
func changed(t *testing.T, name string, change func(map[string]any)) []byte {
	t.Helper()
	var payload map[string]any
	require.NoError(t, json.Unmarshal(fixture(t, name), &payload))
	change(payload)
	out, err := json.Marshal(payload)
	require.NoError(t, err)
	return out
}

func parse(t *testing.T, event string, payload []byte) render.Event {
	t.Helper()
	e, err := render.Parse(event, payload)
	require.NoError(t, err)
	require.NotNil(t, e)
	return e
}

type shown struct {
	texts  []string
	label  string
	url    string
	accent int
}

func show(t *testing.T, m render.Message) shown {
	t.Helper()
	require.Equal(t, 1<<15, m.Flags)
	require.NotNil(t, m.AllowedMentions.Parse)
	require.Empty(t, m.AllowedMentions.Parse)
	require.Len(t, m.Components, 1)
	container := m.Components[0]
	require.Equal(t, 17, container.Type)
	out := shown{accent: container.AccentColor}
	total := 0
	for _, c := range container.Components {
		switch c.Type {
		case 10:
			out.texts = append(out.texts, c.Content)
			total += utf8.RuneCountInString(c.Content)
		case 1:
			require.Len(t, c.Components, 1)
			b := c.Components[0]
			require.Equal(t, 2, b.Type)
			require.Equal(t, 5, b.Style)
			require.LessOrEqual(t, utf8.RuneCountInString(b.Label), 80)
			require.LessOrEqual(t, len(b.URL), 512)
			out.label, out.url = b.Label, b.URL
		default:
			t.Fatalf("unexpected component type %d", c.Type)
		}
	}
	require.LessOrEqual(t, total, 4000)
	return out
}

const repo = "[Codertocat/Hello-World](https://github.com/Codertocat/Hello-World)"

func TestPingFromARepository(t *testing.T) {
	p, err := render.ParsePing(fixture(t, "ping"))
	require.NoError(t, err)
	require.Equal(t, render.Ping{Kind: "repository", Target: "Octocoders/Hello-World", URL: "https://github.com/Octocoders/Hello-World"}, p)

	s := show(t, p.Render())
	require.Equal(t, []string{"Connected to [Octocoders/Hello-World](https://github.com/Octocoders/Hello-World). Its events will appear here."}, s.texts)
	require.Equal(t, "Open on GitHub", s.label)
	require.Equal(t, "https://github.com/Octocoders/Hello-World", s.url)
	require.Equal(t, 0xCEDA84, s.accent)
}

func TestPingFromAnOrganization(t *testing.T) {
	p, err := render.ParsePing(fixture(t, "ping-with-organization"))
	require.NoError(t, err)
	require.Equal(t, render.Ping{Kind: "organization", Target: "Octocoders", URL: "https://github.com/Octocoders"}, p)

	_, err = render.ParsePing([]byte(`{"hook": {"type": "App"}}`))
	require.Error(t, err)
}

func TestPingLinksToTheNameNotToThePayloadsURL(t *testing.T) {
	payload := changed(t, "ping", func(p map[string]any) {
		p["repository"].(map[string]any)["html_url"] = "https://evil.example/Octocoders/Hello-World"
	})
	p, err := render.ParsePing(payload)
	require.NoError(t, err)
	require.Equal(t, "https://github.com/Octocoders/Hello-World", p.URL)
	require.Equal(t, "https://github.com/Octocoders/Hello-World", show(t, p.Render()).url)
}

func TestPingWithAnUnusualNameIsRefused(t *testing.T) {
	for _, name := range []string{
		"",
		"Octocoders",
		"Octocoders/Hello-World/more",
		"/Hello-World",
		"Octocoders/",
		"Octo](https://evil.example)/x",
		"Octocoders/Hello](https://evil.example)",
		"Octo coders/Hello-World",
		"Octocoders/Hello World",
		"Octocoders/<@123>",
		"Octo.coders/Hello-World",
		"Octocoders/Hello-World\n",
		"Octocoders/.",
		"Octocoders/..",
		strings.Repeat("a", 40) + "/Hello-World",
		"Octocoders/" + strings.Repeat("a", 101),
	} {
		payload := changed(t, "ping", func(p map[string]any) { p["repository"].(map[string]any)["full_name"] = name })
		_, err := render.ParsePing(payload)
		require.Error(t, err, name)
	}
	for _, login := range []string{
		"",
		"Octocoders/Hello-World",
		"Octo](https://evil.example)",
		"Octo coders",
		"<@123>",
		"Octo.coders",
		strings.Repeat("a", 40),
	} {
		payload := changed(t, "ping-with-organization", func(p map[string]any) { p["organization"].(map[string]any)["login"] = login })
		_, err := render.ParsePing(payload)
		require.Error(t, err, login)
	}

	p, err := render.ParsePing(changed(t, "ping", func(p map[string]any) {
		p["repository"].(map[string]any)["full_name"] = strings.Repeat("a", 39) + "/" + strings.Repeat("b.-_", 25)
	}))
	require.NoError(t, err)
	require.Equal(t, "https://github.com/"+p.Target, p.URL)
	for _, name := range []string{"Octocoders/.github", "Octocoders/a..b", "Octocoders/.a", "Octocoders/a."} {
		p, err = render.ParsePing(changed(t, "ping", func(p map[string]any) { p["repository"].(map[string]any)["full_name"] = name }))
		require.NoError(t, err, name)
		require.Equal(t, name, p.Target)
	}
	p, err = render.ParsePing(changed(t, "ping-with-organization", func(p map[string]any) {
		p["organization"].(map[string]any)["login"] = strings.Repeat("a_-", 13)
	}))
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("a_-", 13), p.Target)

	_, err = render.ParsePing(changed(t, "ping", func(p map[string]any) {
		p["hook"].(map[string]any)["type"] = "Organization"
		p["organization"] = map[string]any{"login": "Octocoders/Hello-World"}
	}))
	require.Error(t, err)
}

func TestPushListsItsCommits(t *testing.T) {
	e := parse(t, "push", fixture(t, "push-with-new-branch"))
	require.Equal(t, render.Facts{Branch: "master", DefaultBranch: "master", Repository: "Hello-World", Sender: "Codertocat"}, e.Facts())

	s := show(t, e.Render())
	require.Equal(t, []string{
		"**Codertocat** pushed a commit to `master` in " + repo,
		"[6113728](https://github.com/Codertocat/Hello-World/commit/6113728f27ae82c7b1a177c8d03f9e96e0adf246) Initial commit · Codertocat",
	}, s.texts)
	require.Equal(t, "Compare changes", s.label)
	require.Equal(t, "https://github.com/Codertocat/Hello-World/commit/6113728f27ae82c7b1a177c8d03f9e96e0adf246", s.url)
}

func TestPushShowsTheFirstFiveCommits(t *testing.T) {
	payload := changed(t, "push-with-new-branch", func(p map[string]any) {
		commit := p["commits"].([]any)[0].(map[string]any)
		var commits []any
		for i := range 8 {
			c := map[string]any{}
			for k, v := range commit {
				c[k] = v
			}
			c["id"] = strings.Repeat(string(rune('a'+i)), 40)
			c["message"] = "Change " + string(rune('A'+i)) + "\n\nWith a body"
			commits = append(commits, c)
		}
		p["commits"] = commits
		p["forced"] = true
	})
	s := show(t, parse(t, "push", payload).Render())
	require.Equal(t, "**Codertocat** force-pushed 8 commits to `master` in "+repo, s.texts[0])
	lines := strings.Split(s.texts[1], "\n")
	require.Len(t, lines, 6)
	require.True(t, strings.HasPrefix(lines[0], "[aaaaaaa](https://github.com/"), lines[0])
	require.Contains(t, lines[0], " Change A · ")
	require.NotContains(t, s.texts[1], "With a body")
	require.Equal(t, "+ 3 more", lines[5])
}

func TestPushOfATagIsMarked(t *testing.T) {
	e := parse(t, "push", fixture(t, "push"))
	require.True(t, e.Facts().Tag)
	require.Empty(t, e.Facts().Branch)
}

func TestPushThatDeletesABranch(t *testing.T) {
	payload := changed(t, "push", func(p map[string]any) { p["ref"] = "refs/heads/old" })
	s := show(t, parse(t, "push", payload).Render())
	require.Equal(t, []string{"**Codertocat** deleted the branch `old` in " + repo}, s.texts)
	require.Equal(t, "https://github.com/Codertocat/Hello-World", s.url)
}

func TestPullRequestOpened(t *testing.T) {
	e := parse(t, "pull_request", fixture(t, "pull_request-opened"))
	require.Equal(t, render.Facts{
		Action: "opened", Branch: "master", Repository: "Hello-World", Labelled: true, Labels: []string{"bug"}, Sender: "Codertocat",
	}, e.Facts())

	s := show(t, e.Render())
	require.Equal(t, []string{
		"**Codertocat** opened the pull request [#2 Update the README with new information.](https://github.com/Codertocat/Hello-World/pull/2) in " + repo,
		"`Codertocat:changes` into `master`\nThis is a pretty simple change that we need to pull into master.",
	}, s.texts)
	require.Equal(t, "View pull request", s.label)
	require.Equal(t, "https://github.com/Codertocat/Hello-World/pull/2", s.url)
}

func TestPullRequestClosedOrMerged(t *testing.T) {
	s := show(t, parse(t, "pull_request", fixture(t, "pull_request-closed")).Render())
	require.Len(t, s.texts, 1)
	require.True(t, strings.HasPrefix(s.texts[0], "**Codertocat** closed the pull request [#2 "), s.texts[0])

	merged := changed(t, "pull_request-closed", func(p map[string]any) { p["pull_request"].(map[string]any)["merged"] = true })
	s = show(t, parse(t, "pull_request", merged).Render())
	require.True(t, strings.HasPrefix(s.texts[0], "**Codertocat** merged the pull request [#2 "), s.texts[0])

	s = show(t, parse(t, "pull_request", fixture(t, "pull_request-reopened")).Render())
	require.True(t, strings.HasPrefix(s.texts[0], "**Codertocat** reopened the pull request [#2 "), s.texts[0])
}

func TestIssues(t *testing.T) {
	e := parse(t, "issues", fixture(t, "issues-opened"))
	require.Equal(t, render.Facts{Action: "opened", Repository: "Hello-World", Labelled: true, Labels: []string{"bug"}, Sender: "Codertocat"}, e.Facts())
	s := show(t, e.Render())
	require.Equal(t, []string{
		"**Codertocat** opened the issue [#1 Spelling error in the README file](https://github.com/Codertocat/Hello-World/issues/1) in " + repo,
		"It looks like you accidently spelled 'commit' with two 't's.",
	}, s.texts)
	require.Equal(t, "View issue", s.label)

	closed := changed(t, "issues-opened", func(p map[string]any) {
		p["action"] = "closed"
		p["issue"].(map[string]any)["state_reason"] = "not_planned"
	})
	s = show(t, parse(t, "issues", closed).Render())
	require.Equal(t, []string{
		"**Codertocat** closed the issue [#1 Spelling error in the README file](https://github.com/Codertocat/Hello-World/issues/1) in " + repo + " as not planned",
	}, s.texts)

	s = show(t, parse(t, "issues", fixture(t, "issues-reopened")).Render())
	require.True(t, strings.HasPrefix(s.texts[0], "**Codertocat** reopened the issue "), s.texts[0])
}

func TestReleasePublished(t *testing.T) {
	e := parse(t, "release", fixture(t, "release-published"))
	require.Equal(t, render.Facts{Action: "published", Repository: "Hello-World", Sender: "Codertocat"}, e.Facts())
	s := show(t, e.Render())
	require.Equal(t, []string{
		"**Codertocat** published the release [0.0.1](https://github.com/Codertocat/Hello-World/releases/tag/0.0.1) in " + repo,
	}, s.texts)
	require.Equal(t, "View release", s.label)

	pre := changed(t, "release-published", func(p map[string]any) {
		r := p["release"].(map[string]any)
		r["prerelease"], r["name"], r["body"] = true, "First *preview*", "## Notes\n- one"
	})
	s = show(t, parse(t, "release", pre).Render())
	require.Equal(t, []string{
		"**Codertocat** published the pre-release [First \\*preview\\*](https://github.com/Codertocat/Hello-World/releases/tag/0.0.1) in " + repo,
		"\\## Notes\n\\- one",
	}, s.texts)
}

func TestUnsupportedEventsAndActionsAreNotParsed(t *testing.T) {
	for _, tt := range []struct {
		event   string
		payload []byte
	}{
		{"workflow_run", changed(t, "workflow_run-completed", func(p map[string]any) { p["action"] = "requested" })},
		{"star", []byte(`{}`)},
		{"pull_request", changed(t, "pull_request-opened", func(p map[string]any) { p["action"] = "assigned" })},
		{"issues", changed(t, "issues-opened", func(p map[string]any) { p["action"] = "pinned" })},
		{"release", changed(t, "release-published", func(p map[string]any) { p["action"] = "unpublished" })},
	} {
		e, err := render.Parse(tt.event, tt.payload)
		require.NoError(t, err, tt.event)
		require.Nil(t, e, tt.event)
	}
	_, err := render.Parse("push", []byte(`{"ref": 5}`))
	require.Error(t, err)
}

func TestUserTextIsEscapedAndCut(t *testing.T) {
	payload := changed(t, "issues-opened", func(p map[string]any) {
		issue := p["issue"].(map[string]any)
		issue["title"] = "**bold** <@123> @everyone [x](https://evil.example) " + strings.Repeat("long ", 100)
		issue["body"] = "<!-- template -->\n# Heading\n> quote\n" + strings.Repeat("word ", 400)
		p["sender"].(map[string]any)["login"] = "under_score"
	})
	s := show(t, parse(t, "issues", payload).Render())
	header, body := s.texts[0], s.texts[1]
	require.True(t, strings.HasPrefix(header, "**under\\_score** opened the issue [#1 \\*\\*bold\\*\\* \\<@123> @everyone \\[x\\]\\(https://evil.example\\) "), header)
	require.Contains(t, header, "…](https://github.com/Codertocat/Hello-World/issues/1)")
	require.NotContains(t, body, "template")
	require.True(t, strings.HasPrefix(body, "\\# Heading\n\\> quote\nword "), body)
	require.True(t, strings.HasSuffix(body, "…"), body)
	require.Less(t, utf8.RuneCountInString(body), 700)
}

func TestLinksAreOnlyGitHubsHTTPSURLs(t *testing.T) {
	for _, url := range []string{
		"javascript:alert(1)",
		"https://github.com.evil.example/Codertocat/Hello-World/issues/1",
		"https://evil.example/github.com/Codertocat/Hello-World/issues/1",
		"https://user@github.com/Codertocat/Hello-World/issues/1",
		"https://@github.com/Codertocat/Hello-World/issues/1",
		"https://github.com@evil.example/Codertocat/Hello-World/issues/1",
		"https://github.com:444/Codertocat/Hello-World/issues/1",
		"https://github.com:/Codertocat/Hello-World/issues/1",
		"http://github.com/Codertocat/Hello-World/issues/1",
		"https://gist.github.com/Codertocat/1",
		"https:github.com/Codertocat/Hello-World/issues/1",
		"//github.com/Codertocat/Hello-World/issues/1",
		"https://github.com/Codertocat/Hello-World/issues/1\t",
		"https://github.com/Codertocat/Hello-World/issues/(1)",
		"https://github.com/" + strings.Repeat("a", 494),
	} {
		payload := changed(t, "issues-opened", func(p map[string]any) { p["issue"].(map[string]any)["html_url"] = url })
		s := show(t, parse(t, "issues", payload).Render())
		require.Empty(t, s.url, url)
		require.Contains(t, s.texts[0], "opened the issue #1 Spelling", url)
	}

	url := "https://github.com/" + strings.Repeat("a", 493)
	payload := changed(t, "issues-opened", func(p map[string]any) { p["issue"].(map[string]any)["html_url"] = url })
	s := show(t, parse(t, "issues", payload).Render())
	require.Equal(t, url, s.url)
	require.Contains(t, s.texts[0], "]("+url+")")
}

func TestMessagesAreJSONForDiscord(t *testing.T) {
	p, err := render.ParsePing(fixture(t, "ping"))
	require.NoError(t, err)
	encoded, err := json.Marshal(p.Render())
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"allowed_mentions":{"parse":[]}`)
	require.Contains(t, string(encoded), `"flags":32768`)
	require.Contains(t, string(encoded), `"accent_color":13556356`)
}

func TestMessagesStayWithinDiscordsTextLimit(t *testing.T) {
	payload := changed(t, "push-with-new-branch", func(p map[string]any) {
		commit := p["commits"].([]any)[0].(map[string]any)
		var commits []any
		for range 6 {
			c := map[string]any{}
			for k, v := range commit {
				c[k] = v
			}
			c["url"] = "https://github.com/" + strings.Repeat("a", 493)
			c["message"] = strings.Repeat("*", 300)
			c["author"] = map[string]any{"username": strings.Repeat("_", 300)}
			commits = append(commits, c)
		}
		p["commits"] = commits
		p["ref"] = "refs/heads/" + strings.Repeat("b", 300)
		p["sender"].(map[string]any)["login"] = strings.Repeat("_", 1000)
	})
	s := show(t, parse(t, "push", payload).Render())
	require.Len(t, s.texts, 2)
}

func TestWorkflowRunFailed(t *testing.T) {
	payload := changed(t, "workflow_run-completed", func(p map[string]any) {
		p["workflow_run"].(map[string]any)["conclusion"] = "failure"
	})
	e := parse(t, "workflow_run", payload)
	require.Equal(t, render.Facts{
		Action: "completed", Concludes: true, Conclusion: "failure", Branch: "master", Repository: "octo-repo", Sender: "Codertocat",
	}, e.Facts())
	s := show(t, e.Render())
	require.Equal(t, []string{
		"The workflow **test** failed on `master` in [octo-org/octo-repo](https://github.com/octo-org/octo-repo)",
		"Run #163, started by **Codertocat**: build\\(test\\): check workflow run event payload",
	}, s.texts)
	require.Equal(t, "View run", s.label)
	require.Equal(t, "https://github.com/octo-org/octo-repo/actions/runs/289782451", s.url)

	s = show(t, parse(t, "workflow_run", fixture(t, "workflow_run-completed")).Render())
	require.True(t, strings.HasPrefix(s.texts[0], "The workflow **test** succeeded on "), s.texts[0])
}
