package ship

import (
	"context"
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
}

// Notifier 送訊息、讀通知；正式的是 liveNotify，測試用假的。
type Notifier interface {
	Send(ctx context.Context, m Message) (id string, err error)
	Get(ctx context.Context, id string) (*sdk.Notification, error)
}

type liveNotify struct{ cfg *Config }

func (l liveNotify) with(ctx context.Context, use func(context.Context, *sdk.Client) error) error {
	h, _ := l.cfg.home(l.cfg.Notify.Home)
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return l.cfg.dial(call, h, func(c *sdk.Client) error { return use(call, c) })
}

func (l liveNotify) Send(ctx context.Context, m Message) (id string, err error) {
	agent := l.cfg.Notify.Agent
	err = l.with(ctx, func(ctx context.Context, c *sdk.Client) error {
		if m.ToAgent {
			_, err := sdk.NewBusClient(c).Send(ctx, &sdk.BusSendRequest{From: "system", To: agent, Kind: sdk.EnvelopeKindRoutine,
				Body: "［上線程式］" + m.Title + "\n" + m.Body, IdempotencyKey: m.Key})
			return err
		}
		req := &sdk.NotifySendRequest{Agent: agent, Category: m.Kind, Title: m.Title, Context: m.Body, Todo: m.Todo, Options: m.Options,
			Urgent: m.Urgent, Task: m.Task, By: &sdk.Actor{Name: "system"}}
		api := sdk.NewNotifyClient(c)
		if m.Shot != "" { // 圖附不上不影響通知本身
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

func (l liveNotify) Get(ctx context.Context, id string) (n *sdk.Notification, err error) {
	err = l.with(ctx, func(ctx context.Context, c *sdk.Client) error {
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
		s.logf("通知寫不進 outbox：%v", err)
	}
}

// flush 送 outbox 裡的；送不到就留著下次再送。
func (s *Ship) flush(ctx context.Context) {
	files, _ := filepath.Glob(filepath.Join(s.outbox(), "*.json"))
	sort.Strings(files)
	for _, f := range files {
		var m Message
		if err := readJSON(f, &m); err != nil {
			_ = os.Rename(f, f+".bad")
			continue
		}
		id, err := s.Notify.Send(ctx, m)
		if err != nil {
			s.logf("通知先留著，等一下再送（%s）：%v", m.Title, err)
			return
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
