package render

import "fmt"

var releaseTexts = map[string]string{
	"published":   "%s published the release %s in %s",
	"released":    "%s published the release %s in %s",
	"prereleased": "%s published the pre-release %s in %s",
	"created":     "%s created the release %s in %s",
	"edited":      "%s edited the release %s in %s",
	"deleted":     "%s deleted the release %s in %s",
}

const releaseViewText = "View release"

type releaseEvent struct {
	Action  string `json:"action"`
	Release struct {
		Name       string `json:"name"`
		TagName    string `json:"tag_name"`
		Body       string `json:"body"`
		HTMLURL    string `json:"html_url"`
		Prerelease bool   `json:"prerelease"`
	} `json:"release"`
	Repository repository `json:"repository"`
	Sender     user       `json:"sender"`
}

func (e *releaseEvent) supported() bool {
	_, ok := releaseTexts[e.Action]
	return ok
}

func (e *releaseEvent) Facts() Facts {
	return Facts{Action: e.Action, Repository: e.Repository.Name, Sender: e.Sender.Login}
}

func (e *releaseEvent) Render() Message {
	r := e.Release
	text := releaseTexts[e.Action]
	if e.Action == "published" && r.Prerelease {
		text = releaseTexts["prereleased"]
	}
	name := r.Name
	if name == "" {
		name = r.TagName
	}
	user, repo := bold(e.Sender.Login), link(e.Repository.FullName, e.Repository.HTMLURL)
	if e.Action == "deleted" {
		return message(fmt.Sprintf(text, user, bold(cut(name, maxTitle)), repo), "", openOnGitHub, e.Repository.HTMLURL)
	}
	var body string
	if e.Action != "edited" {
		body = excerpt(r.Body)
	}
	return message(fmt.Sprintf(text, user, link(cut(name, maxTitle), r.HTMLURL), repo), body, releaseViewText, r.HTMLURL)
}
