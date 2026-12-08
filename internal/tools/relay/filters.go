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
