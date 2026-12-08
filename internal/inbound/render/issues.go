package render

import (
	"fmt"
	"strconv"
)

var issueTexts = map[string]string{
	"opened":   "%s opened the issue %s in %s",
	"closed":   "%s closed the issue %s in %s",
	"reopened": "%s reopened the issue %s in %s",
	"edited":   "%s edited the issue %s in %s",
	"deleted":  "%s deleted the issue %s in %s",
}

var issueClosedTexts = map[string]string{
	"not_planned": "%s closed the issue %s in %s as not planned",
	"duplicate":   "%s closed the issue %s in %s as a duplicate",
}

const issueViewText = "View issue"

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

func (e *issuesEvent) Render() Message {
	issue := e.Issue
	text := issueTexts[e.Action]
	if closed, ok := issueClosedTexts[issue.StateReason]; ok && e.Action == "closed" {
		text = closed
	}
	title := "#" + strconv.Itoa(issue.Number) + " " + cut(issue.Title, maxTitle)
	user, repo := bold(e.Sender.Login), link(e.Repository.FullName, e.Repository.HTMLURL)
	if e.Action == "deleted" {
		return message(fmt.Sprintf(text, user, bold(title), repo), "", openOnGitHub, e.Repository.HTMLURL)
	}
	var body string
	if e.Action == "opened" {
		body = excerpt(issue.Body)
	}
	return message(fmt.Sprintf(text, user, link(title, issue.HTMLURL), repo), body, issueViewText, issue.HTMLURL)
}
