package render

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const pingText = "Connected to %s. Its events will appear here."

// The tools bot shows a target only when it matches these, so the hub must not store anything else.
var (
	repositoryName    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,39}/[A-Za-z0-9._-]{1,100}$`)
	organizationLogin = regexp.MustCompile(`^[A-Za-z0-9_-]{1,39}$`)
)

// Ping is GitHub's first delivery to a new webhook; it names what the webhook belongs to.
type Ping struct {
	// Kind is repository or organization.
	Kind   string
	Target string
	URL    string
}

// ParsePing reads a ping; it fails unless the ping names a repository or organization the way GitHub writes them.
func ParsePing(payload []byte) (Ping, error) {
	var p struct {
		Hook struct {
			Type string `json:"type"`
		} `json:"hook"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Organization struct {
			Login string `json:"login"`
		} `json:"organization"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return Ping{}, err
	}
	// . and .. would make the link resolve to another page on github.com.
	_, repo, _ := strings.Cut(p.Repository.FullName, "/")
	var ping Ping
	switch {
	case p.Hook.Type == "Repository" && repositoryName.MatchString(p.Repository.FullName) && repo != "." && repo != "..":
		ping = Ping{Kind: "repository", Target: p.Repository.FullName}
	case p.Hook.Type == "Organization" && organizationLogin.MatchString(p.Organization.Login):
		ping = Ping{Kind: "organization", Target: p.Organization.Login}
	default:
		return Ping{}, errors.New("a ping from neither a repository nor an organization")
	}
	ping.URL = "https://github.com/" + ping.Target
	return ping, nil
}

func (p Ping) Render() Message {
	return message(fmt.Sprintf(pingText, link(p.Target, p.URL)), "", openOnGitHub, p.URL)
}
