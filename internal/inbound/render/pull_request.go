package render

import (
	"fmt"
	"strconv"
)

var pullRequestTexts = map[string]string{
	"opened":             "%s opened the pull request %s in %s",
	"closed":             "%s closed the pull request %s in %s",
	"reopened":           "%s reopened the pull request %s in %s",
	"edited":             "%s edited the pull request %s in %s",
	"ready_for_review":   "%s marked the pull request %s in %s as ready for review",
	"converted_to_draft": "%s turned the pull request %s in %s back into a draft",
	"synchronize":        "%s pushed to the pull request %s in %s",
}

const (
	pullRequestMergedText   = "%s merged the pull request %s in %s"
	pullRequestBranchesText = "%s into %s"
	pullRequestViewText     = "View pull request"
)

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

func (e *pullRequestEvent) Render() Message {
	pr := e.PullRequest
	text := pullRequestTexts[e.Action]
	if e.Action == "closed" && pr.Merged {
		text = pullRequestMergedText
	}
	header := fmt.Sprintf(text,
		bold(e.Sender.Login),
		link("#"+strconv.Itoa(pr.Number)+" "+cut(pr.Title, maxTitle), pr.HTMLURL),
		link(e.Repository.FullName, e.Repository.HTMLURL),
	)
	var body string
	if e.Action == "opened" {
		body = fmt.Sprintf(pullRequestBranchesText, code(pr.Head.Label), code(pr.Base.Ref))
		if text := excerpt(pr.Body); text != "" {
			body += "\n" + text
		}
	}
	return message(header, body, pullRequestViewText, pr.HTMLURL)
}
