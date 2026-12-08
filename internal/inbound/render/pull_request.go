package render

import "strconv"

var pullRequestTexts = map[string]string{
	"opened":             "github-pr-opened",
	"closed":             "github-pr-closed",
	"reopened":           "github-pr-reopened",
	"edited":             "github-pr-edited",
	"ready_for_review":   "github-pr-ready",
	"converted_to_draft": "github-pr-draft",
	"synchronize":        "github-pr-pushed",
}

type pullRequestEvent struct {
	Action      string `json:"action"`
	PullRequest struct {
		Number  int     `json:"number"`
		Title   string  `json:"title"`
		Body    string  `json:"body"`
		HTMLURL string  `json:"html_url"`
		Merged  bool    `json:"merged"`
		Labels  []label `json:"labels"`
		Base    struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			Label string `json:"label"`
		} `json:"head"`
	} `json:"pull_request"`
	Repository repository `json:"repository"`
	Sender     user       `json:"sender"`
}

func (e *pullRequestEvent) supported() bool {
	_, ok := pullRequestTexts[e.Action]
	return ok
}

func (e *pullRequestEvent) Facts() Facts {
	return Facts{
		Action:     e.Action,
		Branch:     e.PullRequest.Base.Ref,
		Repository: e.Repository.Name,
		Labelled:   true,
		Labels:     labelNames(e.PullRequest.Labels),
		Sender:     e.Sender.Login,
	}
}

func (e *pullRequestEvent) Render(t *Texts) Message {
	pr := e.PullRequest
	id := pullRequestTexts[e.Action]
	if e.Action == "closed" && pr.Merged {
		id = "github-pr-merged"
	}
	header := t.Text(id, map[string]any{
		"user": bold(e.Sender.Login),
		"pr":   link("#"+strconv.Itoa(pr.Number)+" "+cut(pr.Title, maxTitle), pr.HTMLURL),
		"repo": link(e.Repository.FullName, e.Repository.HTMLURL),
	})
	var body string
	if e.Action == "opened" {
		body = t.Text("github-pr-branches", map[string]any{"head": code(pr.Head.Label), "base": code(pr.Base.Ref)})
		if text := excerpt(pr.Body); text != "" {
			body += "\n" + text
		}
	}
	return message(header, body, t.Text("github-pr-view", nil), pr.HTMLURL)
}
