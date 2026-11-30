package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
)

func (s *InfoService) GetInfo(context.Context, *hubv1.GetInfoRequest) (*hubv1.GetInfoResponse, error) {
	return &hubv1.GetInfoResponse{Version: s.version}, nil
}
