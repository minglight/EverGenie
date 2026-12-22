package session

import (
	"context"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/engine/fake"
	"github.com/minglight/evergenie/sdk"
)

// nightAt 把時鐘調到家的時區下一天的 h 點 m 分。
func (f *fixture) nightAt(h, m int) {
	now := f.h.Clock.Now().In(f.m.config.Location())
	f.h.Clock.Set(time.Date(now.Year(), now.Month(), now.Day()+1, h, m, 0, 0, now.Location()))
}

// spoke 讓她開好、說過一輪話。
func (f *fixture) spoke(t *testing.T) {
	t.Helper()
	f.open(t, "code")
	f.event(t, sdk.EngineEventTypeSessionStarted)
	f.h.Clock.Advance(time.Minute)
	f.event(t, sdk.EngineEventTypeTurnStarted)
	f.event(t, sdk.EngineEventTypeTurnEnded)
	f.m.settle()
}

// 沒有夜間整理的秘書：凌晨閒著就接回原對話重開、清掉；清過、之後沒再說話的，下一晚不動；又說過話的下一晚再清。
func TestNightSweepClearsLongConversation(t *testing.T) {
	f := setup(t)
	f.spoke(t)
	f.e.Configure(fake.Behavior{CommandSessionID: "fake-cleared"})
	f.nightAt(3, 50)
	f.tick()
	if n := len(f.startRequests()); n != 1 {
		t.Fatalf("還沒到補清的時間不動：%d", n)
	}
	f.h.Clock.Advance(15 * time.Minute)
	f.tick()
	rs := f.startRequests()
	if len(rs) != 2 || rs[1].ResumeSessionID != "fake-code" {
		t.Fatalf("要接回原對話重開：%+v", rs)
	}
	f.event(t, sdk.EngineEventTypeSessionStarted)
	f.m.settle()
	f.h.Clock.Advance(rotateRetryAfter)
	f.tick()
	if calls := f.commandCalls(); len(calls) != 1 || calls[0].Command != sdk.SessionCommandClear {
		t.Fatalf("要清掉一次：%+v", calls)
	}
	f.nightAt(4, 5)
	f.tick()
	if n := len(f.startRequests()); n != 2 {
		t.Fatalf("清掉之後沒說過話，不用再清：%d", n)
	}
	f.event(t, sdk.EngineEventTypeTurnStarted)
	f.event(t, sdk.EngineEventTypeTurnEnded)
	f.nightAt(4, 5)
	f.tick()
	if n := len(f.startRequests()); n != 3 {
		t.Fatalf("又說過話，下一晚再清：%d", n)
	}
}

// 清掉的時間記在狀態檔：服務重開之後不會把剛清過的再清一次。
func TestNightSweepRemembersClearAcrossRestart(t *testing.T) {
	f := setup(t)
	f.spoke(t)
	_, err := f.m.Command(context.Background(), "code", sdk.SessionCommandClear, "", "owner(web)")
	must(t, err)
	f.m.mu.Lock()
	e := f.m.entries["code"]
	data, err := f.m.encodeState(e)
	want := e.clearedAt
	f.m.mu.Unlock()
	must(t, err)
	if want.IsZero() || instant(e.record.Fields["cleared_at"]).IsZero() || len(data) == 0 {
		t.Fatalf("清掉的時間要寫進狀態檔：%v", e.record.Fields["cleared_at"])
	}
	f.nightAt(4, 5)
	f.tick()
	if n := len(f.startRequests()); n != 1 {
		t.Fatalf("主人剛清過、沒再說話，不用補清：%d", n)
	}
}

// 正在忙、剛閒下來、在等主人回答、還有背景工作在跑的：今晚不動。
func TestNightSweepLeavesActiveConversation(t *testing.T) {
	for name, set := range map[string]func(e *entry, now time.Time){
		"忙著":     func(e *entry, _ time.Time) { e.session.State = sdk.SessionStateBusy },
		"等主人回答":  func(e *entry, _ time.Time) { e.session.Pending = &sdk.Pending{ID: "p"} },
		"剛閒下來":   func(e *entry, now time.Time) { e.session.StateSince = now.Add(-nightSweepIdle + time.Minute) },
		"主人剛說話":  func(e *entry, now time.Time) { e.session.LastUserAt = now.Add(-time.Minute) },
		"背景工作在跑": func(e *entry, _ time.Time) { e.background = 1 },
		"不是常駐":   func(e *entry, _ time.Time) { e.session.Kind = sdk.SessionKindWork },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.spoke(t)
			f.nightAt(4, 30)
			now := f.h.Clock.Now()
			f.m.mu.Lock()
			defer f.m.mu.Unlock()
			e := f.m.entries["code"]
			copy := *e
			if !f.m.nightSweepDue(&copy, now) {
				t.Fatal("前提：平常這時候要清")
			}
			set(e, now)
			if f.m.nightSweepDue(e, now) {
				t.Fatal("不該清")
			}
		})
	}
}

// 沒清成（例如輸入框有字）：同一晚不會一直重開她，下一晚再試。
func TestNightSweepTriesOncePerNight(t *testing.T) {
	f := setup(t)
	f.spoke(t)
	f.e.Configure(fake.Behavior{CommandReason: sdk.CommandTyping})
	f.nightAt(4, 0)
	f.tick()
	f.event(t, sdk.EngineEventTypeSessionStarted)
	f.m.settle()
	for i := 0; i < 100; i++ {
		f.h.Clock.Advance(rotateRetryAfter)
		f.tick()
	}
	if n := len(f.startRequests()); n != 2 {
		t.Fatalf("一晚只重開一次：%d", n)
	}
	f.nightAt(4, 0)
	f.tick()
	if n := len(f.startRequests()); n != 3 {
		t.Fatalf("下一晚再試：%d", n)
	}
}
