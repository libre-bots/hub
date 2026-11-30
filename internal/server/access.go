package server

import (
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Fill it before the server starts.
type access struct {
	owners map[string]string
	public map[string]bool
}

func newAccess() *access {
	return &access{owners: map[string]string{}, public: map[string]bool{}}
}

func (a *access) own(service, bot string) { a.owners[service] = bot }

func (a *access) open(services ...string) {
	for _, s := range services {
		a.public[s] = true
	}
}

func (a *access) check(fullMethod string, c Client, authenticated bool) error {
	service := serviceOf(fullMethod)
	if a.public[service] {
		return nil
	}
	if !authenticated {
		return status.Error(codes.Unauthenticated, "missing or unknown token")
	}
	if owner, ok := a.owners[service]; ok && owner != c.Bot {
		return status.Error(codes.PermissionDenied, "service belongs to another bot")
	}
	return nil
}

func serviceOf(fullMethod string) string {
	rest := strings.TrimPrefix(fullMethod, "/")
	service, _, _ := strings.Cut(rest, "/")
	return service
}
