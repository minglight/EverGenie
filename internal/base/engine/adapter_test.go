package engine

import (
	"context"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

// startRecorder 是假的引擎：只記下 Start 收到的請求。
type startRecorder struct {
	sdk.EngineAPI
	got *sdk.EngineStartRequest
}

func (r *startRecorder) Start(_ context.Context, req *sdk.EngineStartRequest) (*sdk.EngineStartResponse, error) {
	r.got = req
	return &sdk.EngineStartResponse{}, nil
}

// ENG-20：家長鎖上的對話不帶主人核准過的規則（帶進來的也拿掉）；沒鎖照常帶。
func TestAdapterStartDropsRulesWhenLocked(t *testing.T) {
	rules := []sdk.PolicyRule{{Agent: "science", Action: sdk.ActionClassWrite, Scope: "make"}}
	api := &startRecorder{}
	a := &adapter{api: api, account: "main", rules: func(string) []sdk.PolicyRule { return rules }}
	if _, err := a.Start(context.Background(), &sdk.EngineStartRequest{Name: "science", Agent: "science"}); err != nil {
		t.Fatal(err)
	}
	if len(api.got.Rules) != 1 || api.got.Account != "main" {
		t.Fatalf("沒鎖要帶核准過的規則：%+v", api.got)
	}
	if _, err := a.Start(context.Background(), &sdk.EngineStartRequest{Name: "science", Agent: "science", Locked: true, Rules: rules}); err != nil {
		t.Fatal(err)
	}
	if !api.got.Locked || len(api.got.Rules) != 0 {
		t.Fatalf("鎖上不帶規則：%+v", api.got)
	}
}
