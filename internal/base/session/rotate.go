package session

import (
	"context"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 夜間整理後的重開（RotateNightly，state.go）接回原對話之後，等她閒著再下清掉或整理（SES-9、DEV-173）：
// 接回原對話，平台的遠端連線（平台的 App 裡那一個對話）跟著接回，不會每晚多一個同名的；
// 接回的對話還帶著舊的開場，清掉或整理之後才換成這次重開帶的新開場（記憶、附加規則）。
// 只在重開後還沒開始任何一輪時下：她先開始做事了（有人貼話、排程）就不下了，免得把剛交代的事清掉，留到下一晚。
// 下的時候剛好有人正貼話、輸入框有字：過 rotateRetryAfter 由 Tick 再試，試了 rotateCmdMax 次都沒成也留到下一晚。

const (
	rotateCmdMax     = 5
	rotateRetryAfter = time.Minute
)

// rotateDue 拿著 m.mu 看：接回重開的對話閒著了、還沒在下、到了可以再試的時間，就佔住下的位置。
func (m *Module) rotateDue(e *entry) bool {
	if e.rotateCmd == "" || e.rotateSending || e.session.State != sdk.SessionStateIdle || e.session.Pending != nil {
		return false
	}
	if m.d.Clock.Now().Before(e.rotateNext) {
		return false
	}
	e.rotateSending = true
	e.rotateTries++
	return true
}

// rotateTurnStarted 拿著 m.mu：她開始了一輪就不下了。核心自己下的清掉、整理不會讓引擎回報開始一輪，
// 所以正在下的時候收到的也是別人給她的話：一樣不下，rotateNow 看到 rotateCmd 變了就不再試。
func (m *Module) rotateTurnStarted(e *entry) {
	if e.rotateCmd == "" {
		return
	}
	e.rotateCmd = ""
	if m.log != nil {
		m.log.Warn("夜間重開後她先開始做事了，這次不清掉或整理，留到下一晚", "session", e.session.Name)
	}
}

// rotateSpawn 放開 m.mu 之後在背景下；對話服務在停就不下，等 Tick 再試。
func (m *Module) rotateSpawn(ctx context.Context, name string) {
	if m.spawn(context.WithoutCancel(ctx), func(c context.Context) { m.rotateNow(c, name) }) {
		return
	}
	m.mu.Lock()
	if e := m.entries[name]; e != nil {
		e.rotateSending = false
	}
	m.mu.Unlock()
}

// rotateNow 下清掉或整理；command 自己會再看她是不是閒著、有沒有人正貼話給她。
func (m *Module) rotateNow(ctx context.Context, name string) {
	m.mu.Lock()
	e := m.entries[name]
	if e == nil {
		m.mu.Unlock()
		return
	}
	cmd := e.rotateCmd
	if cmd == "" {
		e.rotateSending = false
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	_, err := m.command(ctx, name, cmd, "", "system")
	m.mu.Lock()
	defer m.mu.Unlock()
	e.rotateSending = false
	if e.rotateCmd != cmd {
		return
	}
	if err == nil {
		e.rotateCmd = ""
		return
	}
	if e.rotateTries >= rotateCmdMax {
		e.rotateCmd = ""
		m.warn("夜間重開後清不掉或整理不了對話，留到下一晚", err)
		return
	}
	e.rotateNext = m.d.Clock.Now().Add(rotateRetryAfter)
}
