package ship

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// fakeHome 是一個真的聽 socket 的假家（只有用得到的幾個方法）。
type fakeHome struct {
	sdk.SystemAPI
	sdk.BusAPI
	sdk.SessionAPI
	mu     sync.Mutex
	state  sdk.Lifecycle
	opened []string
	closed []string
	body   string
	notes  []sdk.NotifySendRequest
}

type fakeSystem struct{ sdk.SystemAPI }

func (fakeSystem) Doctor(context.Context, *sdk.SystemDoctorRequest) (*sdk.SystemDoctorResponse, error) {
	return &sdk.SystemDoctorResponse{Checks: []sdk.DoctorCheck{
		{ID: versionCheck, Ok: true, Detail: versionPrefix + "1.2.3-4-gabcdef12"},
		{ID: "z.error", Severity: sdk.DoctorSeverityError}, {ID: "a.error", Severity: sdk.DoctorSeverityError}, {ID: "w", Severity: sdk.DoctorSeverityWarn}}}, nil
}

type fakeBus struct {
	sdk.BusAPI
	h *fakeHome
}

func (b fakeBus) Send(_ context.Context, r *sdk.BusSendRequest) (*sdk.BusSendResponse, error) {
	b.h.mu.Lock()
	defer b.h.mu.Unlock()
	b.h.body = r.To + "：" + r.Body
	return &sdk.BusSendResponse{Envelope: &sdk.Envelope{ID: "e1"}}, nil
}
func (b fakeBus) Get(context.Context, *sdk.BusGetRequest) (*sdk.BusGetResponse, error) {
	b.h.mu.Lock()
	defer b.h.mu.Unlock()
	return &sdk.BusGetResponse{Envelope: &sdk.Envelope{ID: "e1", Lifecycle: b.h.state}}, nil
}

type fakeSession struct {
	sdk.SessionAPI
	h *fakeHome
}

func (s fakeSession) Open(_ context.Context, r *sdk.SessionOpenRequest) (*sdk.SessionOpenResponse, error) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	s.h.opened = append(s.h.opened, r.Agent+"/"+r.Name)
	return &sdk.SessionOpenResponse{Session: &sdk.Session{Name: r.Name}}, nil
}
func (s fakeSession) Close(_ context.Context, r *sdk.SessionCloseRequest) (*sdk.SessionCloseResponse, error) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	s.h.closed = append(s.h.closed, r.Name)
	return &sdk.SessionCloseResponse{}, nil
}

// serveHome 開一個假家，回設定；remote＝經假的 ssh 去看。
func serveHome(t *testing.T, h *fakeHome, remote bool) (liveHomes, Home) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ship-t-") // socket 路徑有長度上限
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	sock := filepath.Join(dir, "runtime", "sockets", "api.sock")
	go func() {
		defer close(done)
		_ = sdk.Serve(ctx, sock, map[string]any{"system": fakeSystem{}, "bus": fakeBus{h: h}, "session": fakeSession{h: h}, "notify": fakeNotify{h: h}})
	}()
	t.Cleanup(func() { cancel(); <-done; os.RemoveAll(dir) })
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("假家沒開起來")
		}
	}
	board := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { fmt.Fprint(rw, "ok") }))
	t.Cleanup(board.Close)
	now := time.Date(2026, 3, 3, 12, 0, 0, 0, time.UTC)
	logs := filepath.Join(dir, "runtime", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	line := func(at, level string) string {
		return `{"time":"` + at + `","level":"` + level + `","msg":"\"level\":\"ERROR\" 私人內容"}` + "\n"
	}
	if err := os.WriteFile(filepath.Join(logs, "2026-03-03.jsonl"), []byte(line("2026-03-03T10:00:00Z", "ERROR")+line("2026-03-03T11:30:00Z", "ERROR")+line("2026-03-03T11:31:00Z", "INFO")+line("2026-03-03T11:40:00.5Z", "ERROR")), 0o644); err != nil {
		t.Fatal(err)
	}
	ssh := filepath.Join(dir, "ssh")
	script := `#!/bin/sh
for last; do :; done
while [ $# -gt 0 ]; do
  if [ "$1" = -L ]; then ln -s "${2#*:}" "${2%%:*}"; exec sleep 60; fi
  shift
done
exec /bin/sh -c "$last"
`
	if err := os.WriteFile(ssh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{loc: time.UTC, SSH: []string{ssh, "-q"}}
	home := Home{Name: "家", Target: "x", Agent: "admin", Socket: sock, BoardURL: board.URL}
	if remote {
		home.Host = "somewhere"
	}
	return liveHomes{cfg, func() time.Time { return now }}, home
}

// 看一個真的在聽的家：版本、要處理的健康檢查、看板、那段時間裡的錯誤紀錄；經 ssh 看別台也一樣。
func TestProbeReadsLiveHome(t *testing.T) {
	for name, remote := range map[string]bool{"這台": false, "別台": true} {
		t.Run(name, func(t *testing.T) {
			l, h := serveHome(t, &fakeHome{}, remote)
			p, err := l.Probe(context.Background(), h, l.now().Add(-time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			if p.Version != "1.2.3-4-gabcdef12" || strings.Join(p.Errors, ",") != "a.error,z.error" || !p.Board || len(p.Logs) != 2 || p.Down {
				t.Errorf("看到的不對：%+v", p)
			}
			h.Socket += ".gone"
			h.LogDir = "/nowhere"
			if p, err = l.Probe(context.Background(), h, l.now()); err != nil || !p.Down {
				t.Errorf("家沒開要說 Down：%+v %v", p, err)
			}
		})
	}
	l, h := serveHome(t, &fakeHome{}, true)
	l.cfg.SSH = []string{"/usr/bin/false"}
	if _, err := l.Probe(context.Background(), h, l.now()); !errors.Is(err, errUnreachable) {
		t.Errorf("連不到那台要分得出來：%v", err)
	}
}

// 測試對話：真的開、真的送、等到回了才算；用完關掉。
func TestTalkWaitsForReply(t *testing.T) {
	old := talkEvery
	talkEvery = 5 * time.Millisecond
	defer func() { talkEvery = old }()
	fh := &fakeHome{state: sdk.LifecycleReplied}
	l, h := serveHome(t, fh, false)
	if err := l.Talk(context.Background(), h, "k"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(fh.opened, "") != "admin/ship-check" || strings.Join(fh.closed, "") != "ship-check" || !strings.HasPrefix(fh.body, "ship-check：") {
		t.Errorf("%+v", fh)
	}
	fh.mu.Lock()
	fh.state = sdk.LifecycleFailed
	fh.mu.Unlock()
	if err := l.Talk(context.Background(), h, "k2"); err == nil {
		t.Error("沒回完不算過")
	}
}

// 跟上線前比：本來就有的問題、重開多的幾筆紀錄不算變差。
func TestProbeWorse(t *testing.T) {
	now := time.Date(2026, 3, 3, 12, 0, 0, 0, time.UTC)
	logs := func(n int, ago time.Duration) []time.Time { return slices.Repeat([]time.Time{now.Add(-ago)}, n) }
	before := Probe{Errors: []string{"old"}, Board: true, At: now, Since: now.Add(-time.Hour), Logs: append(logs(20, 50*time.Minute), logs(3, 5*time.Minute)...)}
	hour, ten := now.Add(-time.Hour), now.Add(-10*time.Minute)
	for name, c := range map[string]struct {
		p   Probe
		bad string
	}{
		"一樣":      {Probe{Errors: []string{"old"}, Board: true, At: now, Since: ten, Logs: logs(3+logSlack, 0)}, ""},
		"多一項":     {Probe{Errors: []string{"new", "old"}, Board: true}, "new"},
		"看板壞了":    {Probe{}, "看板打不開"},
		"一小時差不多":  {Probe{Board: true, At: now, Since: hour, Logs: logs(23+logSlack, 0)}, ""},
		"錯誤紀錄暴增":  {Probe{Board: true, At: now, Since: ten, Logs: logs(9, 0)}, "上線前 3 筆，上線後 9 筆"}, // 只跟一樣長的 10 分鐘比，不拿一整個小時的 23 筆墊著
		"家沒有回應":   {Probe{Down: true}, "沒有回應"},
		"原本的問題好了": {Probe{Board: true}, ""},
	} {
		if got := c.p.compare(before).bad + c.p.louder(before); (got == "") != (c.bad == "") || !strings.Contains(got, c.bad) {
			t.Errorf("%s：%q", name, got)
		}
	}
	if (Probe{}).compare(Probe{}).bad != "" {
		t.Error("上線前看板就打不開的，不怪這一件")
	}
}

func TestRunsMatchesCommitByPrefix(t *testing.T) {
	sha := "abcdef1234567890abcdef1234567890abcdef12"
	for v, ok := range map[string]bool{"0.2.0-15-gabcdef1": true, "0.2.0-15-gabcdef12345": true, "abcdef12": true, "0.2.0-15-gabcdef9": false, "0.2.0": false, "0.2.0-15-gabcdef1-dirty": false, "": false} {
		if runs(v, sha) != ok {
			t.Errorf("%q：%v", v, !ok)
		}
	}
}

// ssh 斷一次：先重試，不當成連不到；一直不行才算。我們自己要停的時候，不說家壞了。
func TestProbeSurvivesOneSSHDrop(t *testing.T) {
	l, h := serveHome(t, &fakeHome{}, true)
	good := l.cfg.SSH[0]
	flaky := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\nn=$(cat \"$0.n\" 2>/dev/null || echo 0); echo $((n+1)) >\"$0.n\"\n[ $((n % 2)) = 1 ] || exit 255\nexec " + good + " \"$@\"\n" // 每兩次斷一次
	if err := os.WriteFile(flaky, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	l.cfg.SSH = []string{flaky}
	p, err := l.Probe(context.Background(), h, l.now().Add(-time.Hour))
	if err != nil || p.Down || p.Version == "" || !p.Board || len(p.Logs) != 2 {
		t.Errorf("斷一次不能看錯：%+v %v", p, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, host := range []string{"", h.Host} {
		h.Host = host
		if p, err := l.Probe(ctx, h, l.now()); !errors.Is(err, context.Canceled) || p.Down {
			t.Errorf("自己要停的（%q）：%+v %v", host, p, err)
		}
	}
}

// 程式資料夾停在哪個 commit；別台的 ~ 由那台展開。
func TestHeadReadsHomeRepo(t *testing.T) {
	home := os.Getenv("HOME")
	dir := filepath.Join(home, "it's a repo")
	for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "commit", "-q", "--allow-empty", "-m", "x"}} {
		c := exec.Command("git", args...)
		c.Env = cleanEnv()
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
	}
	l, h := serveHome(t, &fakeHome{}, true)
	h.Repo = "~/it's a repo"
	far, err := l.Head(context.Background(), h)
	if err != nil || len(far) != 40 {
		t.Fatalf("%q %v", far, err)
	}
	h.Host, h.Repo = "", dir
	if near, err := l.Head(context.Background(), h); err != nil || near != far {
		t.Errorf("%q %v", near, err)
	}
	h.Repo = "/nowhere"
	if _, err := l.Head(context.Background(), h); err == nil || errors.Is(err, errUnreachable) {
		t.Errorf("看不出來要說，但不是連不到：%v", err)
	}
}

type fakeNotify struct {
	sdk.NotifyAPI
	h *fakeHome
}

func (n fakeNotify) Send(_ context.Context, r *sdk.NotifySendRequest) (*sdk.NotifySendResponse, error) {
	n.h.mu.Lock()
	defer n.h.mu.Unlock()
	n.h.notes = append(n.h.notes, *r)
	return &sdk.NotifySendResponse{Notification: &sdk.Notification{ID: "M-1"}}, nil
}

// 例行報告（上線了、退好了、公開推好了）放系統那一道、不推手機；停下來要人看的照推。真的送到家的請求要長這樣。
func TestRoutineReportsDoNotPush(t *testing.T) {
	fh := &fakeHome{}
	l, h := serveHome(t, fh, false)
	h.Target = "workshop"
	l.cfg.Notify = NotifyConfig{Home: "workshop", Agent: "admin"}
	for _, m := range []Message{{Key: "a", Kind: sdk.CategoryDone, Title: "上線了", Routine: true}, {Key: "b", Kind: sdk.CategoryApprove, Title: "停下來了", Urgent: true}} {
		if id, err := (liveNotify{l.cfg}).Send(context.Background(), h, m); err != nil || id != "M-1" {
			t.Fatal(id, err)
		}
	}
	if a, b := fh.notes[0], fh.notes[1]; a.Lane != sdk.NotifyLaneSystem || a.Urgent || b.Lane != "" || !b.Urgent {
		t.Errorf("%+v", fh.notes)
	}

	w := newWorld(t)
	w.branch("bad", map[string]string{"app.txt": "BROKEN\n"})
	w.branch("good", map[string]string{"other.txt": "x\n"})
	w.submit("bad")
	w.submit("good")
	w.reach(2, StateDone)
	for _, title := range []string{"已經自動退回", "上線了"} {
		if m := w.mustTell(title); !m.Routine || m.Urgent {
			t.Errorf("%s 是例行報告：%+v", title, m)
		}
	}
}
