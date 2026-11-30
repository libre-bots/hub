package hub

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *PrivacyService) ExportUserData(ctx context.Context, req *hubv1.ExportUserDataRequest) (*hubv1.ExportUserDataResponse, error) {
	if err := server.ValidateID(req.UserId); err != nil {
		return nil, err
	}
	bot := server.MustClient(ctx).Bot
	data, err := s.owners.For(bot).ExportUser(ctx, req.UserId)
	if err != nil {
		return nil, server.Internal("export user data", err)
	}
	if data == nil {
		data = map[string]any{}
	}
	out, err := json.Marshal(envelope{
		Bot:        bot,
		UserID:     strconv.FormatUint(req.UserId, 10),
		ExportedAt: s.now().UTC().Format(time.RFC3339),
		Data:       data,
	})
	if err != nil {
		return nil, server.Internal("encode user export", err)
	}
	return &hubv1.ExportUserDataResponse{Json: string(out)}, nil
}

type envelope struct {
	Bot        string `json:"bot"`
	UserID     string `json:"user_id"`
	ExportedAt string `json:"exported_at"`
	Data       any    `json:"data"`
}
