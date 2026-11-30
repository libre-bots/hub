package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *GuildService) GuildJoined(ctx context.Context, req *hubv1.GuildJoinedRequest) (*hubv1.GuildJoinedResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	locale, err := joinLocale(req.PreferredLocale)
	if err != nil {
		return nil, err
	}
	row, err := s.q.UpsertGuild(ctx, sqlc.UpsertGuildParams{
		Bot:         server.MustClient(ctx).Bot,
		GuildID:     int64(req.GuildId),
		Locale:      locale,
		MemberCount: memberCount(req.MemberCount),
		Now:         s.now(),
	})
	if err != nil {
		return nil, server.Internal("register guild", err)
	}
	return &hubv1.GuildJoinedResponse{Settings: settings(row.GuildID, row.Locale)}, nil
}
