package render

import (
	"fmt"
	"strings"
)

const (
	pushText        = "%s pushed %s to %s in %s"
	pushForcedText  = "%s force-pushed %s to %s in %s"
	pushCreatedText = "%s created the branch %s in %s"
	pushDeletedText = "%s deleted the branch %s in %s"
	pushMoreText    = "+ %d more"
	pushCompareText = "Compare changes"

	shownCommits = 5
)

func commitCount(n int) string {
	if n == 1 {
		return "a commit"
	}
	return fmt.Sprintf("%d commits", n)
}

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

func (e *pushEvent) Render() Message {
	branch, _ := strings.CutPrefix(e.Ref, "refs/heads/")
	user, repo := bold(e.Sender.Login), link(e.Repository.FullName, e.Repository.HTMLURL)
	var header string
	switch {
	case e.Deleted:
		return message(fmt.Sprintf(pushDeletedText, user, code(branch), repo), "", openOnGitHub, e.Repository.HTMLURL)
	case e.Created && len(e.Commits) == 0:
		return message(fmt.Sprintf(pushCreatedText, user, code(branch), repo), "", openOnGitHub, e.Compare)
	case e.Forced:
		header = fmt.Sprintf(pushForcedText, user, commitCount(len(e.Commits)), code(branch), repo)
	default:
		header = fmt.Sprintf(pushText, user, commitCount(len(e.Commits)), code(branch), repo)
	}
	var lines []string
	for i, c := range e.Commits {
		if i == shownCommits {
			lines = append(lines, fmt.Sprintf(pushMoreText, len(e.Commits)-shownCommits))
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
	return message(header, strings.Join(lines, "\n"), pushCompareText, e.Compare)
}
