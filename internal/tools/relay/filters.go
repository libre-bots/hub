package relay

// Filters decide which GitHub events a connection delivers; the hub stores them as JSON.
type Filters struct {
	Events       []EventFilter `json:"events"`
	Branches     []string      `json:"branches"`
	Repositories []string      `json:"repositories"`
	Labels       []string      `json:"labels"`
	IgnoredUsers []string      `json:"ignored_users"`
}

type EventFilter struct {
	Event       string   `json:"event"`
	Actions     []string `json:"actions"`
	Conclusions []string `json:"conclusions"`
}

// Event is a GitHub event the relay renders.
type Event struct {
	// Actions are the actions it renders; push has none.
	Actions []string
	// Concludes is true for events that end with a conclusion such as failure.
	Concludes bool
}

// Events are the GitHub events the relay renders, by their X-GitHub-Event name.
var Events = map[string]Event{
	"push":         {},
	"pull_request": {Actions: []string{"opened", "closed", "reopened", "edited", "ready_for_review", "converted_to_draft", "synchronize"}},
	"issues":       {Actions: []string{"opened", "closed", "reopened", "edited", "deleted"}},
	"release":      {Actions: []string{"published", "released", "prereleased", "created", "edited", "deleted"}},
	"workflow_run": {Actions: []string{"completed"}, Concludes: true},
}

// DefaultFilters are the filters of a new connection.
func DefaultFilters() Filters {
	return Filters{
		Events: []EventFilter{
			{Event: "push"},
			{Event: "pull_request", Actions: []string{"opened", "closed"}},
			{Event: "issues", Actions: []string{"opened", "closed"}},
			{Event: "release", Actions: []string{"published"}},
			{Event: "workflow_run", Actions: []string{"completed"}, Conclusions: []string{"failure"}},
		},
	}
}
