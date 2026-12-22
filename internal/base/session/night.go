package session

import (
	"context"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 每晚補清（SES-79、DEV-186）：夜間整理（SCH-8）做完會清掉那位秘書的對話，但有兩種清不到——沒有夜間整理排程的秘書
// （例如新加的），和整理那一刻她在忙、排程改到臨時對話做的（SES-10）。對話一直接著寫，開起來就越來越慢。
// 所以凌晨這段時間核心自己再看一遍：還有上次清掉之後說過話的常駐對話，閒著夠久就先請她寫一份昨天的摘要，再接回原對話重開、清掉（跟夜間整理同一條路，rotate.go）。

const (
	// 家的時區，nightSweepFrom 點到 nightSweepTo 點（不含）：排在夜間整理（3 點多）後面、早上的排程前面。
	nightSweepFrom = 4
	nightSweepTo   = 6
	// nightSweepIdle：閒著滿這麼久才清，免得清掉主人熬夜正在聊的。
	nightSweepIdle = 30 * time.Minute
	// nightAskMax：請她寫摘要後最多等這麼久；過了（卡在確認、額度用完）這晚就算了，不會拖到白天才清。
	nightAskMax = time.Hour
)

// nightSweepDue 拿著 m.mu 看：這個對話今晚要不要補清。要的話順手記下今晚試過了：一晚只試一次，沒清成留到下一晚。
// 停著的也算（隨選秘書閒置就收掉，下次接回還是同一段）：請她寫摘要的那則會把她開起來。
// 等主人回答（Pending）、還有背景工作在跑、正要清的都不動。
func (m *Module) nightSweepDue(e *entry, now time.Time) bool {
	local := now.In(m.config.Location())
	if local.Hour() < nightSweepFrom || local.Hour() >= nightSweepTo {
		return false
	}
	s := e.session
	if s.Kind != sdk.SessionKindResident || (s.State != sdk.SessionStateIdle && s.State != sdk.SessionStateStopped) || s.Pending != nil || s.EngineSessionID == "" {
		return false
	}
	if e.background > 0 || e.nightAsk != "" || e.rotateWant != "" || e.rotateCmd != "" || e.rotateSending {
		return false
	}
	if !s.LastTurnEndAt.After(e.clearedAt) {
		return false // 清掉之後沒再說過話
	}
	if midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location()); !e.clearedAt.Before(midnight) {
		return false // 今晚已經清過（夜間整理）：之後又跑了排程也不再清，免得把昨天的摘要換成那件小事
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

// nightClaim：夜間整理後要清掉之前，先佔住她的派送位置（inFlight），讀摘要、關、開的這幾秒派送器不貼新的話進來。
// 她又在忙、在等主人回答、有人正貼話，或主人剛剛還在說話：不清，回 ok=false（04:00 之後補清會再看）。呼叫時拿著她的 sessionLock。
func (m *Module) nightClaim(name string) (release func(), ok bool) {
	m.dispatchMu.Lock()
	if m.inFlight[name] {
		m.dispatchMu.Unlock()
		return nil, false
	}
	m.inFlight[name] = true
	m.dispatchMu.Unlock()
	release = func() {
		m.dispatchMu.Lock()
		delete(m.inFlight, name)
		m.dispatchMu.Unlock()
		m.wakeDelivery()
	}
	m.mu.Lock()
	e := m.entries[name]
	busy := e != nil && (e.session.State == sdk.SessionStateBusy || e.session.State == sdk.SessionStateWaiting || e.session.Pending != nil ||
		(!e.ownerTalk.IsZero() && m.d.Clock.Now().Before(e.ownerTalk.Add(nightSweepIdle))))
	m.mu.Unlock()
	if busy {
		release()
		return nil, false
	}
	return release, true
}

// nightSweepAsk 補清的第一步：請她把昨天的事寫成幾行（SES-80）。送不出去就算了，留到下一晚。
func (m *Module) nightSweepAsk(ctx context.Context, name string, now time.Time) {
	if s, ok := m.State(name); ok && s == sdk.SessionStateStopped && !m.wakeable(ctx, name) {
		return // 停用的、叫不起來的不動
	}
	env, err := m.d.Bus.Send(ctx, &sdk.Envelope{
		Kind: sdk.EnvelopeKindRoutine, Route: sdk.EnvelopeRouteCore, From: "system", To: name,
		Body:           "［夜間收尾］這段對話等一下會清掉，讓明天從頭開始；記憶、日誌都還在，要長期記得的先寫進記憶。不要推播、不要找主人說話。\n\n" + platform.NightSummaryAsk,
		IdempotencyKey: "night:" + name + "#" + now.In(m.config.Location()).Format(time.DateOnly),
	})
	if err != nil {
		m.warn("請秘書寫昨天的摘要失敗，留到下一晚", err)
		return
	}
	m.mu.Lock()
	if e := m.entries[name]; e != nil {
		e.nightAsk, e.nightAskAt = env.ID, now
	}
	m.mu.Unlock()
}

// nightSweepClear 補清的第二步：她寫完了（或沒寫成）就在背景接回重開並清掉。還沒寫完就等下一次 Tick；
// 這中間主人來說話了就不清，留到下一晚。
func (m *Module) nightSweepClear(ctx context.Context, name string) {
	m.mu.Lock()
	e := m.entries[name]
	if e == nil {
		m.mu.Unlock()
		return
	}
	id, asked, talked := e.nightAsk, e.nightAskAt, e.ownerTalk
	m.mu.Unlock()
	done := func() {
		m.mu.Lock()
		if e.nightAsk == id {
			e.nightAsk = ""
		}
		m.mu.Unlock()
	}
	if talked.After(asked) {
		done()
		return
	}
	if m.d.Clock.Now().Sub(asked) > nightAskMax {
		done()
		if m.log != nil {
			m.log.Warn("請她寫昨天的摘要等太久，今晚不清了，留到下一晚", "session", name)
		}
		return
	}
	env, err := m.d.Bus.Get(ctx, id)
	if err != nil {
		if platform.CodeOf(err) == sdk.ErrorCodeNotFound {
			done()
		}
		return
	}
	switch env.Lifecycle {
	case sdk.LifecycleReplied, sdk.LifecycleFailed, sdk.LifecycleInterrupted:
	default:
		return
	}
	m.background(ctx, name, func(ctx context.Context) {
		release, ok := m.quiet(name, false)
		if !ok {
			return // 還在忙：下一次 Tick 再看
		}
		defer release()
		done()
		if err := m.rotateWith(ctx, name, sdk.SessionCommandClear); err != nil {
			m.warn("凌晨補清對話失敗，留到下一晚", err)
		}
	})
}

// 她剛寫完時，最後一則有時晚一點才進對話記錄：沒看到就隔 nightSummaryRetry 再讀，最多 nightSummaryReads 次。
const nightSummaryReads = 3

var nightSummaryRetry = time.Second

// nightSummary 讀她最後一輪寫的摘要（SES-80）：只看最後一則別人的話之後她說的；沒照格式寫、讀不到都回空的，不擋清掉。
func (m *Module) nightSummary(ctx context.Context, name string) string {
	for i := 0; i < nightSummaryReads; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ""
			case <-time.After(nightSummaryRetry):
			}
		}
		rctx, cancel := context.WithTimeout(ctx, m.limits.Transcript)
		msgs, err := m.readChat(rctx, name, "")
		cancel()
		if err != nil {
			m.warn("讀不到昨天的摘要", err)
			return ""
		}
		for k := len(msgs) - 1; k >= 0 && msgs[k].Kind != sdk.ChatKindUser; k-- {
			if msgs[k].Kind != sdk.ChatKindAssistant {
				continue
			}
			if text := platform.NightSummaryOf(msgs[k].Text); text != "" {
				return text
			}
		}
	}
	return ""
}
