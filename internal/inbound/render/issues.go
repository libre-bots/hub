package render

import "strconv"

var issueTexts = map[string]string{
	"opened":   "github-issue-opened",
	"closed":   "github-issue-closed",
	"reopened": "github-issue-reopened",
	"edited":   "github-issue-edited",
	"deleted":  "github-issue-deleted",
}

type issuesEvent struct {
	Action string `json:"action"`
	Issue  struct {
		Number      int     `json:"number"`
		Title       string  `json:"title"`
		Body        string  `json:"body"`
		HTMLURL     string  `json:"html_url"`
		StateReason string  `json:"state_reason"`
		Labels      []label `json:"labels"`
	} `json:"issue"`
	Repository repository `json:"repository"`
	Sender     user       `json:"sender"`
}

func (e *issuesEvent) supported() bool {
	_, ok := issueTexts[e.Action]
	return ok
}

func (e *issuesEvent) Facts() Facts {
	return Facts{
		Action:     e.Action,
		Repository: e.Repository.Name,
		Labelled:   true,
		Labels:     labelNames(e.Issue.Labels),
		Sender:     e.Sender.Login,
	}
}

func (e *issuesEvent) Render(t *Texts) Message {
	issue := e.Issue
	id := issueTexts[e.Action]
	if e.Action == "closed" && (issue.StateReason == "not_planned" || issue.StateReason == "duplicate") {
		id = "github-issue-closed-" + issue.StateReason
	}
	title := "#" + strconv.Itoa(issue.Number) + " " + cut(issue.Title, maxTitle)
	args := map[string]any{
		"user":  bold(e.Sender.Login),
		"issue": link(title, issue.HTMLURL),
		"repo":  link(e.Repository.FullName, e.Repository.HTMLURL),
	}
	if e.Action == "deleted" {
		args["issue"] = bold(title)
		return message(t.Text(id, args), "", t.Text("github-open", nil), e.Repository.HTMLURL)
	}
	var body string
	if e.Action == "opened" {
		body = excerpt(issue.Body)
	}
	return message(t.Text(id, args), body, t.Text("github-issue-view", nil), issue.HTMLURL)
}
