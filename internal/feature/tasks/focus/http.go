package focus

import (
	"context"
	"errors"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// Routes 登記要掛的 sdk 服務（app.RouteProvider）：服務名 "focus"。
func (m *Module) Routes() []app.Mount {
	return []app.Mount{{Service: "focus", Impl: &service{m: m}}}
}

// service 實作 sdk.FocusAPI：驗操作者、呼叫本模組、把錯誤轉成 API 錯誤。
type service struct{ m *Module }

var _ sdk.FocusAPI = (*service)(nil)

func (s *service) fail(err error) error {
	out := platform.SDKError(err)
	if out.Code == sdk.ErrorCodeInternal && !errors.Is(err, context.Canceled) {
		s.m.log.Error("request failed", "error", err)
	}
	return out
}

func (s *service) List(ctx context.Context, _ *sdk.FocusListRequest) (*sdk.FocusListResponse, error) {
	items, err := s.m.Today(ctx)
	if err != nil {
		return nil, s.fail(err)
	}
	return &sdk.FocusListResponse{Items: items}, nil
}

func (s *service) Add(ctx context.Context, req *sdk.FocusAddRequest) (*sdk.FocusAddResponse, error) {
	by, err := platform.ActorName(req.By)
	if err != nil {
		return nil, s.fail(err)
	}
	items, err := s.m.Add(ctx, req.Kind, req.ID, by)
	if err != nil {
		return nil, s.fail(err)
	}
	return &sdk.FocusAddResponse{Items: items}, nil
}

func (s *service) Remove(ctx context.Context, req *sdk.FocusRemoveRequest) (*sdk.FocusRemoveResponse, error) {
	by, err := platform.ActorName(req.By)
	if err != nil {
		return nil, s.fail(err)
	}
	items, added, err := s.m.Remove(ctx, req.Kind, req.ID, by)
	if err != nil {
		return nil, s.fail(err)
	}
	return &sdk.FocusRemoveResponse{Items: items, Added: added}, nil
}

func (s *service) More(ctx context.Context, req *sdk.FocusMoreRequest) (*sdk.FocusMoreResponse, error) {
	if _, err := platform.ActorName(req.By); err != nil {
		return nil, s.fail(err)
	}
	items, added, err := s.m.More(ctx)
	if err != nil {
		return nil, s.fail(err)
	}
	return &sdk.FocusMoreResponse{Items: items, Added: added}, nil
}
