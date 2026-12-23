package ship

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// Message 是要送出去的一則。先存進 outbox/ 再送：家剛好在重開或那台連不上時，晚一點會再送，不會掉。
type Message struct {
	Key     string       `json:"key"`
	ToAgent bool         `json:"to_agent"` // 傳話給職位（退件）；不是就發通知給主人
	Kind    sdk.Category `json:"category,omitempty"`
	Title   string       `json:"title"`
	Body    string       `json:"body"`
	Todo    string       `json:"todo,omitempty"`
	Options []string     `json:"options,omitempty"`
	Urgent  bool         `json:"urgent,omitempty"`
	Task    string       `json:"task,omitempty"`
	Shot    string       `json:"shot,omitempty"`
	Item    int          `json:"item,omitempty"` // 要記住通知編號的那一件（等主人點頭）
	// Routine：例行報告（上線了、退好了、推好了），放系統那一道、不推手機；停下來要人看的才推
	Routine bool `json:"routine,omitempty"`

	at string // 測試用：送到哪個家
}

// Notifier 送訊息、讀通知；正式的是 liveNotify，測試用假的。
type Notifier interface {
	Send(ctx context.Context, h Home, m Message) (id string, err error)
	Get(ctx context.Context, h Home, id string) (*sdk.Notification, error)
}

type liveNotify struct{ cfg *Config }

func (l liveNotify) with(ctx context.Context, h Home, use func(context.Context, *sdk.Client) error) error {
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return l.cfg.dial(call, h, func(c *sdk.Client) error { return use(call, c) })
}

func (l liveNotify) Send(ctx context.Context, h Home, m Message) (id string, err error) {
	agent := l.cfg.Notify.Agent
	if h.Target != l.cfg.Notify.Home { // 備援的家不一定有那個職位
		agent = h.Agent
	}
	err = l.with(ctx, h, func(ctx context.Context, c *sdk.Client) error {
		if m.ToAgent {
			_, err := sdk.NewBusClient(c).Send(ctx, &sdk.BusSendRequest{From: "system", To: agent, Kind: sdk.EnvelopeKindRoutine,
				Body: "［上線程式］" + m.Title + "\n" + m.Body, IdempotencyKey: m.Key})
			return err
		}
		req := &sdk.NotifySendRequest{Agent: agent, Category: m.Kind, Title: m.Title, Context: m.Body, Todo: m.Todo, Options: m.Options,
			Urgent: m.Urgent, Task: m.Task, By: &sdk.Actor{Name: "system"}}
		if m.Routine {
			req.Lane = sdk.NotifyLaneSystem
		}
		if h.Target != l.cfg.Notify.Home { // 單號是另一個家的
			req.Task = ""
		}
		api := sdk.NewNotifyClient(c)
		if m.Shot != "" && h.Host == "" { // 圖附不上不影響通知本身
			if up, err := api.Share(ctx, &sdk.ShareRequest{Path: m.Shot, Agent: agent}); err == nil {
				req.Image = up.URL
			}
		}
		res, err := api.Send(ctx, req)
		if err == nil && res.Notification != nil {
			id = res.Notification.ID
		}
		return err
	})
	return id, err
}

func (l liveNotify) Get(ctx context.Context, h Home, id string) (n *sdk.Notification, err error) {
	err = l.with(ctx, h, func(ctx context.Context, c *sdk.Client) error {
		res, err := sdk.NewNotifyClient(c).Get(ctx, &sdk.NotifyGetRequest{ID: id})
		if err == nil {
			n = res.Notification
		}
		return err
	})
	return n, err
}

func (s *Ship) outbox() string { return filepath.Join(s.Store.Root, "outbox") }

// tell 把一則放進 outbox 並馬上試送一次。
func (s *Ship) tell(ctx context.Context, m Message) {
	s.post(m)
	s.flush(ctx)
}

// post 只放進 outbox；同一個 key 只會有一則。換狀態的通知先 post 再存狀態：存完才寫的話，剛好在中間被關掉就沒有人知道了
// （反過來最多重複說一次）。
func (s *Ship) post(m Message) {
	name := strings.NewReplacer("/", "-", ":", "-").Replace(m.Key)
	if err := writeJSON(filepath.Join(s.outbox(), name+".json"), m); err != nil {
		s.logf("通知寫不進 outbox，先記在記憶體裡送：%v", err)
		s.loose = append(s.loose, m)
	}
}

// unsent 是還沒送出去的有幾則、看不懂送不了的有幾則。
func (s *Ship) unsent() (waiting, bad int) {
	a, _ := filepath.Glob(filepath.Join(s.outbox(), "*.json"))
	b, _ := filepath.Glob(filepath.Join(s.outbox(), "*.bad"))
	return len(a), len(b)
}

// send 依序試每個家，回送到的那一則（「家/編號」）。down 記住這一輪連不上的家，後面的不用每則都等一次。
func (s *Ship) send(ctx context.Context, m Message, down map[string]bool) (string, error) {
	err := errors.New("每個家都連不上")
	for i, h := range s.Cfg.notifyHomes() {
		if down[h.Target] {
			continue
		}
		msg := m
		if i > 0 {
			first, _ := s.Cfg.home(s.Cfg.Notify.Home)
			msg.Body = "（" + first.Name + "送不到，改從這裡說）\n" + m.Body
		}
		id, e := s.Notify.Send(ctx, h, msg)
		if e == nil {
			if id != "" {
				id = h.Target + "/" + id
			}
			return id, nil
		}
		err = fmt.Errorf("%s：%w", h.Name, e)
		var said *sdk.Error
		if !errors.As(e, &said) || said.Code == sdk.ErrorCodeUnavailable { // 家有回話、只是不收這一則的，後面的還可以試
			down[h.Target] = true
		}
	}
	return "", err
}

// notice 讀一則送出去過的通知。
func (s *Ship) notice(ctx context.Context, id string) (*sdk.Notification, error) {
	target, id, _ := strings.Cut(id, "/")
	h, ok := s.Cfg.home(target)
	if !ok {
		return nil, fmt.Errorf("設定裡沒有「%s」這個家了", target)
	}
	return s.Notify.Get(ctx, h, id)
}

// flush 送 outbox 裡的；送不到就留著，一分鐘後再送。
func (s *Ship) flush(ctx context.Context) {
	files, _ := filepath.Glob(filepath.Join(s.outbox(), "*.json"))
	if len(files) == s.held && s.Now().Before(s.flushAt) && s.flushAt.Sub(s.Now()) <= probeEvery { // 剛試過都送不到，也沒有新的
		return
	}
	s.held = 0
	sort.Strings(files)
	down := map[string]bool{}
	loose := s.loose
	s.loose = nil
	for _, m := range loose {
		if _, err := s.send(ctx, m, down); err != nil {
			s.loose = append(s.loose, m)
		}
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		var m Message
		if err := readJSON(f, &m); err != nil {
			_ = os.Rename(f, f+".bad")
			continue
		}
		id, err := s.send(ctx, m, down)
		if err != nil {
			s.logf("通知先留著，等一下再送（%s）：%v", m.Title, err)
			s.held, s.flushAt = s.held+1, s.Now().Add(probeEvery)
			continue
		}
		if m.Item > 0 && id != "" {
			if it, err := s.Store.Get(m.Item); err == nil {
				it.Notice = id
				if err := s.Store.Save(it); err != nil {
					s.logf("記不下通知編號：%v", err)
				}
			}
		}
		_ = os.Remove(f)
	}
}

func (it *Item) shot() string {
	if len(it.Shots) == 0 {
		return ""
	}
	return it.Shots[0]
}

func (it *Item) title() string {
	switch it.Kind {
	case KindUndo:
		return fmt.Sprintf("第 %d 件（退掉第 %d 件）", it.ID, it.Undo)
	case KindKeep:
		return fmt.Sprintf("第 %d 件（第 %d 件到此為止）", it.ID, it.Undo)
	}
	return fmt.Sprintf("第 %d 件（%s %s）", it.ID, it.Task, it.Summary)
}
