package session

import (
	"context"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 每晚補清（SES-79、DEV-186）：夜間整理（SCH-8）做完會清掉那位秘書的對話，但有兩種清不到——沒有夜間整理排程的秘書
// （例如新加的），和整理那一刻她在忙、排程改到臨時對話做的（SES-10）。對話一直接著寫，開起來就越來越慢。
// 所以凌晨這段時間核心自己再看一遍：還有上次清掉之後說過話的常駐對話，閒著夠久就接回原對話重開、清掉（跟夜間整理同一條路，rotate.go）。

const (
	// 家的時區，nightSweepFrom 點到 nightSweepTo 點（不含）：排在夜間整理（3 點多）後面、早上的排程前面。
	nightSweepFrom = 4
	nightSweepTo   = 6
	// nightSweepIdle：閒著滿這麼久才清，免得清掉主人熬夜正在聊的。
	nightSweepIdle = 30 * time.Minute
)

// nightSweepDue 拿著 m.mu 看：這個對話今晚要不要補清。要的話順手記下今晚試過了：一晚只試一次，沒清成留到下一晚。
// 等主人回答（Pending）、還有背景工作在跑、正要清的都不動。
func (m *Module) nightSweepDue(e *entry, now time.Time) bool {
	local := now.In(m.config.Location())
	if local.Hour() < nightSweepFrom || local.Hour() >= nightSweepTo {
		return false
	}
	s := e.session
	if s.Kind != sdk.SessionKindResident || s.State != sdk.SessionStateIdle || s.Pending != nil || s.EngineSessionID == "" {
		return false
	}
	if e.background > 0 || e.rotateWant != "" || e.rotateCmd != "" || e.rotateSending {
		return false
	}
	if !s.LastTurnEndAt.After(e.clearedAt) {
		return false // 清掉之後沒再說過話
	}
	if now.Before(s.StateSince.Add(nightSweepIdle)) || now.Before(s.LastUserAt.Add(nightSweepIdle)) {
		return false
	}
	night := local.Format(time.DateOnly)
	if e.nightTried == night {
		return false
	}
	e.nightTried = night
	return true
}

// nightSweep 在背景接回重開並清掉；決定之後她又有話要做了就不動。
func (m *Module) nightSweep(ctx context.Context, name string) {
	live, err := m.d.Bus.List(ctx, name, sdk.LifecycleNotified, sdk.LifecycleReceived, sdk.LifecycleWorking, sdk.LifecycleBlocked)
	if err != nil || len(live) > 0 {
		return
	}
	m.background(ctx, name, func(ctx context.Context) {
		release, ok := m.quiet(name, false)
		if !ok {
			return
		}
		defer release()
		if err := m.rotateWith(ctx, name, sdk.SessionCommandClear); err != nil {
			m.warn("凌晨補清對話失敗，留到下一晚", err)
		}
	})
}
