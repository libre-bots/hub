package render

import (
	"encoding/json"
	"errors"
	"fmt"
)

const pingText = "Connected to %s. Its events will appear here."

// Ping is GitHub's first delivery to a new webhook; it names what the webhook belongs to.
type Ping struct {
	// Kind is repository or organization.
	Kind   string
	Target string
	URL    string
}

func ParsePing(payload []byte) (Ping, error) {
	var p struct {
		Hook struct {
			Type string `json:"type"`
		} `json:"hook"`
		Repository   repository `json:"repository"`
		Organization struct {
			Login string `json:"login"`
		} `json:"organization"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return Ping{}, err
	}
	switch {
	case p.Hook.Type == "Repository" && p.Repository.FullName != "":
		return Ping{Kind: "repository", Target: p.Repository.FullName, URL: p.Repository.HTMLURL}, nil
	case p.Hook.Type == "Organization" && p.Organization.Login != "":
		return Ping{Kind: "organization", Target: p.Organization.Login, URL: "https://github.com/" + p.Organization.Login}, nil
	}
	return Ping{}, errors.New("a ping from neither a repository nor an organization")
}

func (p Ping) Render() Message {
	return message(fmt.Sprintf(pingText, link(p.Target, p.URL)), "", openOnGitHub, p.URL)
}
