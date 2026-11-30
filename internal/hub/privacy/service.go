package privacy

import (
	"time"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

type Service struct {
	hubv1.UnimplementedPrivacyServiceServer

	q      *sqlc.Queries
	owners *server.Owners
	now    func() time.Time
}

func Register(s *server.Server) {
	hubv1.RegisterPrivacyServiceServer(s, &Service{
		q:      sqlc.New(s.Pool()),
		owners: s.Owners(),
		now:    s.Now,
	})
}

func counts(in []server.CategoryCount) []*hubv1.CategoryCount {
	out := make([]*hubv1.CategoryCount, len(in))
	for i, c := range in {
		out[i] = &hubv1.CategoryCount{Category: c.Category, Count: uint64(max(c.Count, 0))}
	}
	return out
}
