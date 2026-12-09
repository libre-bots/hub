package github

import (
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

var statusFromSQL = map[sqlc.ToolsGithubStatus]toolsv1.ConnectionStatus{
	sqlc.ToolsGithubStatusWaitingForPing: toolsv1.ConnectionStatus_CONNECTION_STATUS_WAITING_FOR_PING,
	sqlc.ToolsGithubStatusActive:         toolsv1.ConnectionStatus_CONNECTION_STATUS_ACTIVE,
	sqlc.ToolsGithubStatusPaused:         toolsv1.ConnectionStatus_CONNECTION_STATUS_PAUSED,
}

var targetKindFromSQL = map[sqlc.ToolsGithubTargetKind]toolsv1.TargetKind{
	sqlc.ToolsGithubTargetKindRepository:   toolsv1.TargetKind_TARGET_KIND_REPOSITORY,
	sqlc.ToolsGithubTargetKindOrganization: toolsv1.TargetKind_TARGET_KIND_ORGANIZATION,
}

var problemKindFromSQL = map[sqlc.ToolsGithubProblemKind]toolsv1.ProblemKind{
	sqlc.ToolsGithubProblemKindWebhookGone: toolsv1.ProblemKind_PROBLEM_KIND_WEBHOOK_GONE,
}
