package render

import "strings"

const shownCommits = 5

type pushEvent struct {
	Ref        string     `json:"ref"`
	Created    bool       `json:"created"`
	Deleted    bool       `json:"deleted"`
	Forced     bool       `json:"forced"`
	Compare    string     `json:"compare"`
	Repository repository `json:"repository"`
	Sender     user       `json:"sender"`
	Commits    []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		URL     string `json:"url"`
		Author  struct {
			Name     string `json:"name"`
			Username string `json:"username"`
		} `json:"author"`
	} `json:"commits"`
}

func (e *pushEvent) Facts() Facts {
	branch, isBranch := strings.CutPrefix(e.Ref, "refs/heads/")
	if !isBranch {
		branch = ""
	}
	return Facts{
		Branch:        branch,
		DefaultBranch: e.Repository.DefaultBranch,
		Tag:           strings.HasPrefix(e.Ref, "refs/tags/"),
		Repository:    e.Repository.Name,
		Sender:        e.Sender.Login,
	}
}

func (e *pushEvent) Render(t *Texts) Message {
	branch, _ := strings.CutPrefix(e.Ref, "refs/heads/")
	args := map[string]any{
		"user":   bold(e.Sender.Login),
		"branch": code(branch),
		"repo":   link(e.Repository.FullName, e.Repository.HTMLURL),
		"count":  len(e.Commits),
	}
	var header string
	switch {
	case e.Deleted:
		return message(t.Text("github-push-deleted", args), "", t.Text("github-open", nil), e.Repository.HTMLURL)
	case e.Created && len(e.Commits) == 0:
		return message(t.Text("github-push-created", args), "", t.Text("github-open", nil), e.Compare)
	case e.Forced:
		header = t.Text("github-push-forced", args)
	default:
		header = t.Text("github-push", args)
	}
	var lines []string
	for i, c := range e.Commits {
		if i == shownCommits {
			lines = append(lines, t.Text("github-push-more", map[string]any{"count": len(e.Commits) - shownCommits}))
			break
		}
		author := c.Author.Username
		if author == "" {
			author = c.Author.Name
		}
		sha := c.ID
		if len(sha) > 7 {
			sha = sha[:7]
		}
		line := link(sha, c.URL) + " " + escape(cut(firstLine(c.Message), 100))
		if author != "" {
			line += " · " + escape(cut(author, 40))
		}
		lines = append(lines, line)
	}
	return message(header, strings.Join(lines, "\n"), t.Text("github-push-compare", nil), e.Compare)
}
