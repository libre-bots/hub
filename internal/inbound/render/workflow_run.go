package render

import "fmt"

var workflowRunTexts = map[string]string{
	"failure":   "The workflow %s failed on %s in %s",
	"success":   "The workflow %s succeeded on %s in %s",
	"cancelled": "The workflow %s was cancelled on %s in %s",
	"timed_out": "The workflow %s timed out on %s in %s",
}

const (
	workflowRunOtherText = "The workflow %s finished on %s in %s"
	workflowRunBodyText  = "Run #%d, started by %s: %s"
	workflowRunViewText  = "View run"
)

type workflowRunEvent struct {
	Action      string `json:"action"`
	WorkflowRun struct {
		Name       string `json:"name"`
		HeadBranch string `json:"head_branch"`
		Conclusion string `json:"conclusion"`
		RunNumber  int    `json:"run_number"`
		HTMLURL    string `json:"html_url"`
		Actor      user   `json:"actor"`
		HeadCommit struct {
			Message string `json:"message"`
		} `json:"head_commit"`
	} `json:"workflow_run"`
	Workflow struct {
		Name string `json:"name"`
	} `json:"workflow"`
	Repository repository `json:"repository"`
	Sender     user       `json:"sender"`
}

func (e *workflowRunEvent) Facts() Facts {
	return Facts{
		Action:     e.Action,
		Concludes:  true,
		Conclusion: e.WorkflowRun.Conclusion,
		Branch:     e.WorkflowRun.HeadBranch,
		Repository: e.Repository.Name,
		Sender:     e.Sender.Login,
	}
}

func (e *workflowRunEvent) Render() Message {
	run := e.WorkflowRun
	name := run.Name
	if name == "" {
		name = e.Workflow.Name
	}
	text, ok := workflowRunTexts[run.Conclusion]
	if !ok {
		text = workflowRunOtherText
	}
	header := fmt.Sprintf(text, bold(cut(name, maxTitle)), code(run.HeadBranch), link(e.Repository.FullName, e.Repository.HTMLURL))
	body := fmt.Sprintf(workflowRunBodyText, run.RunNumber, bold(run.Actor.Login), escape(cut(firstLine(run.HeadCommit.Message), 100)))
	return message(header, body, workflowRunViewText, run.HTMLURL)
}
