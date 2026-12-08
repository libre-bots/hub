package render

var releaseTexts = map[string]string{
	"published":   "github-release-published",
	"released":    "github-release-published",
	"prereleased": "github-release-prereleased",
	"created":     "github-release-created",
	"edited":      "github-release-edited",
	"deleted":     "github-release-deleted",
}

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

func (e *releaseEvent) Render(t *Texts) Message {
	r := e.Release
	id := releaseTexts[e.Action]
	if e.Action == "published" && r.Prerelease {
		id = "github-release-prereleased"
	}
	name := r.Name
	if name == "" {
		name = r.TagName
	}
	args := map[string]any{
		"user":    bold(e.Sender.Login),
		"release": link(cut(name, maxTitle), r.HTMLURL),
		"repo":    link(e.Repository.FullName, e.Repository.HTMLURL),
	}
	if e.Action == "deleted" {
		args["release"] = bold(cut(name, maxTitle))
		return message(t.Text(id, args), "", t.Text("github-open", nil), e.Repository.HTMLURL)
	}
	var body string
	if e.Action != "edited" {
		body = excerpt(r.Body)
	}
	return message(t.Text(id, args), body, t.Text("github-release-view", nil), r.HTMLURL)
}
