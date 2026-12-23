package ship

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/minglight/evergenie/sdk"
)

const (
	versionCheck  = "config.version" // doctor 裡寫核心版本的那一條
	versionPrefix = "核心版本："
	logSlack      = 5 // 重開本身會多幾筆錯誤紀錄，多這麼多以內不算變差
	keepStamps    = 500
)

// Probe 是一個家某一刻的狀況。
type Probe struct {
	Down    bool        `json:"down,omitempty"`    // 那台連得到，但家沒有回應
	Version string      `json:"version,omitempty"` // 正在跑的核心版本
	Errors  []string    `json:"errors,omitempty"`  // doctor 要處理的項目代號
	Board   bool        `json:"board"`             // 看板首頁打得開
	Logs    []time.Time `json:"logs,omitempty"`    // Since 到 At 之間每一筆錯誤紀錄的時間（最多留 keepStamps 筆）
	Since   time.Time   `json:"since,omitzero"`
	At      time.Time   `json:"at,omitzero"`
	Talk    bool        `json:"talk"` // 上線前測試對話有沒有回（沒回的話上線後就不拿它當標準）
}

// Homes 看各家的狀況；正式的是 liveHomes，測試用假的。
type Homes interface {
	// Probe 看一個家；since 之後的錯誤紀錄才算。連不到那台電腦回 errUnreachable。
	Probe(ctx context.Context, h Home, since time.Time) (Probe, error)
	// Talk 真的送一句話給測試對話、等到她回；key 一樣的不會重送。
	Talk(ctx context.Context, h Home, key string) error
	// Head 看那個家的程式資料夾停在哪個 commit。
	Head(ctx context.Context, h Home) (string, error)
}

var errUnreachable = errors.New("連不到那台電腦")

// 健康檢查裡退回去也不會好的紅字：主人某一筆資料寫壞、某個排程寫錯。上線前就有的跟這一版無關，只提醒；
// 上線後才冒出來的可能就是這一版寫壞的，但資料已經寫了，退程式不一定對，所以不自動退、請人來看（rise）。
var notOurs = map[string]string{"data.invalid": "有資料寫壞（data.invalid）", "schedule.jobs": "有排程要處理（schedule.jobs）"}

// stuckCheck：有對話卡住；每個卡住的對話一條。一個可能只是剛好（問題很大、模型慢），要別的證據才算這一版的錯。
const (
	stuckCheck = "sessions.stuck"
	stuckMany  = 2 // 上線前沒有、現在一次卡住這麼多個，就算這一版的錯
)

// ours 是跟版本有關的紅字。
func (p Probe) ours() (ids []string) {
	for _, id := range p.Errors {
		if notOurs[id] == "" && id != stuckCheck {
			ids = append(ids, id)
		}
	}
	return ids
}

func (p Probe) count(id string) (n int) {
	for _, e := range p.Errors {
		if e == id {
			n++
		}
	}
	return n
}

// compared 是拿現在跟上線前比的結果。
type compared struct {
	bad   string   // 變差了（空＝沒有）
	stuck bool     // 上線前沒有、現在有一個對話卡住：測試對話也不通才算壞
	notes []string // 上線前就有的，跟這一版無關，只提醒
	rise  []string // notOurs 裡上線後才有、或變多的：要請人看
}

// compare 拿現在跟上線前比。上線前就有的問題不怪這一件；錯誤紀錄另外看（louder）。
func (p Probe) compare(before Probe) (c compared) {
	var bad []string
	if p.Down {
		c.bad = "家沒有回應"
		return c
	}
	known := map[string]bool{}
	for _, id := range before.Errors {
		known[id] = true
	}
	var fresh []string
	for _, id := range p.ours() {
		if !known[id] {
			fresh = append(fresh, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(notOurs)) {
		switch n := p.count(id); {
		case n > before.count(id):
			c.rise = append(c.rise, id)
		case n > 0:
			c.notes = append(c.notes, notOurs[id]+"，上線前就有，跟這一版無關，請負責的秘書處理")
		}
	}
	if n := p.count(stuckCheck); before.count(stuckCheck) == 0 && n >= stuckMany {
		bad = append(bad, fmt.Sprintf("上線前沒有對話卡住，現在卡住 %d 個", n))
	} else {
		c.stuck = n > 0 && before.count(stuckCheck) == 0
	}
	if len(fresh) > 0 {
		bad = append(bad, "健康檢查多了要處理的："+strings.Join(fresh, "、"))
	}
	if !p.Board && before.Board {
		bad = append(bad, "看板打不開")
	}
	c.bad = strings.Join(bad, "；")
	return c
}

// usual 是上線前最後 span 這麼長的時間裡有幾筆錯誤紀錄。
func (p Probe) usual(span time.Duration) (n int) {
	for _, at := range p.Logs {
		if p.At.Sub(at) <= span {
			n++
		}
	}
	return n
}

// louder：錯誤紀錄是不是比上線前多。照一樣長的時間比：換上才 10 分鐘就只跟上線前那 10 分鐘比，不然壞了也要等到快一小時才看得出來。
func (p Probe) louder(before Probe) string {
	if old := before.usual(p.At.Sub(p.Since)); len(p.Logs) > old+logSlack {
		return fmt.Sprintf("錯誤紀錄變多（一樣長的時間裡，上線前 %d 筆，上線後 %d 筆）", old, len(p.Logs))
	}
	return ""
}

const (
	settle    = 3 * time.Minute // 重開後這麼久以內噴的錯誤紀錄不算：關掉重開本來就會多幾筆
	calmAfter = 5 * time.Minute // 這麼久沒有再增加，就不算一直在噴
)

// expected 是照上線前那段時間的平均，span 這麼久大概會有幾筆。
func (p Probe) expected(span time.Duration) float64 {
	if whole := p.At.Sub(p.Since); whole > 0 {
		return float64(len(p.Logs)) * float64(span) / float64(whole)
	}
	return 0
}

// hear 看錯誤紀錄是不是一直在噴，回原因（空＝沒有）；run.Noise 是分開看到幾次。要算一次，兩件都要成立：
// 總數比上線前多（louder）；從上次算過之後（run.Looked）新增的，比照上線前的平均該有的多出不只一筆。
// 上次算過之後一直累積著比，不是只看剛過去的一分鐘：一分鐘的平均幾乎都是 0，那樣零星一筆就會算一次。
// 重開後頭幾分鐘的不算，所以重開那一批湊不出次數。
func (run *HomeRun) hear(p Probe) (why string) {
	if from := run.At.Add(settle); p.Since.Before(from) {
		p.Since, p.Logs = from, slices.DeleteFunc(slices.Clone(p.Logs), func(at time.Time) bool { return !at.After(from) })
	}
	if !p.At.After(p.Since) {
		return ""
	}
	if run.Looked.Before(run.At.Add(settle)) {
		run.Looked = run.At.Add(settle)
	}
	if why = p.louder(run.Baseline); why == "" {
		run.Noise, run.Looked = 0, p.At
		return ""
	}
	fresh := 0
	for _, at := range p.Logs {
		if at.After(run.Looked) {
			fresh++
		}
	}
	switch {
	case float64(fresh) > run.Baseline.expected(p.At.Sub(run.Looked))+1:
		run.Noise, run.Looked = run.Noise+1, p.At
	case p.At.Sub(run.Looked) >= calmAfter:
		run.Noise, run.Looked = 0, p.At
	}
	if run.Noise == 0 {
		return ""
	}
	return why
}

// remind 記一條要寫進完成通知的提醒，同一條只記一次。
func (run *HomeRun) remind(note string) {
	if !slices.Contains(run.Remind, note) {
		run.Remind = append(run.Remind, note)
	}
}

func orUnknown(v string) string {
	if v == "" {
		return "看不出版本"
	}
	return v
}

var versionSHA = regexp.MustCompile(`(?:^|-g)([0-9a-f]{7,40})$`)

// runs：版本字串（scripts/version.sh）指的是不是這個 commit。不同 clone 的短碼長度可能不一樣，所以比開頭；
// 剛好在 tag 上的版本沒有短碼、有沒提交改動的帶 -dirty，都看不出是哪個 commit，不算是。
func runs(version, sha string) bool {
	m := versionSHA.FindStringSubmatch(version)
	return m != nil && sha != "" && strings.HasPrefix(sha, m[1])
}

const sshTries = 3 // 斷一次線先重試，不當成連不到那台

var sshPause = 2 * time.Second

// pause 等一下再試；false＝要停了。
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// dial 連一個家的 API。別台的用 ssh 把它的 socket 接過來，用完就關；接不起來會重試，use 開始之後的錯不重試。
func (c *Config) dial(ctx context.Context, h Home, use func(*sdk.Client) error) error {
	for n := 1; ; n++ {
		began := false
		err := c.dialOnce(ctx, h, func(cl *sdk.Client) error { began = true; return use(cl) })
		if began || !errors.Is(err, errUnreachable) || n == sshTries || !pause(ctx, sshPause) {
			return err
		}
	}
}

func (c *Config) dialOnce(ctx context.Context, h Home, use func(*sdk.Client) error) error {
	h, err := h.located()
	if err != nil {
		return err
	}
	if h.Host == "" {
		return use(sdk.Dial(h.Socket))
	}
	dir, err := os.MkdirTemp("/tmp", "eg-ship-") // socket 路徑有長度上限，系統暫存資料夾太長
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	args := append(append([]string(nil), c.SSH[1:]...), "-o", "ExitOnForwardFailure=yes", "-N", "-L", sock+":"+h.Socket, h.Host)
	tctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(tctx, c.SSH[0], args...)
	cmd.Env = cleanEnv()
	if err := cmd.Start(); err != nil {
		return errUnreachable
	}
	gone := make(chan struct{})
	go func() { _ = cmd.Wait(); close(gone) }()
	defer func() { cancel(); <-gone }()
	for i := 0; ; i++ {
		if _, err := os.Lstat(sock); err == nil {
			return use(sdk.Dial(sock))
		}
		select {
		case <-gone:
			return errUnreachable
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
			if i > 200 {
				return errUnreachable
			}
		}
	}
}

// on 在那個家的電腦上跑一段只看不改的 shell。ssh 自己斷線（結束碼 255）會重試，還是不行才說連不到。
func (c *Config) on(ctx context.Context, h Home, script string) (string, error) {
	for n := 1; ; n++ {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
		if h.Host != "" {
			cmd = exec.CommandContext(ctx, c.SSH[0], append(append([]string(nil), c.SSH[1:]...), h.Host, script)...)
		}
		cmd.Env = cleanEnv()
		out, err := output(cmd, "看那台電腦")
		var exit *exec.ExitError
		if h.Host == "" || !errors.As(err, &exit) || exit.ExitCode() != 255 {
			return out, err
		}
		if n == sshTries || !pause(ctx, sshPause) {
			return "", errUnreachable
		}
	}
}

type liveHomes struct {
	cfg *Config
	now func() time.Time
}

// Head：程式資料夾的 HEAD。
func (l liveHomes) Head(ctx context.Context, h Home) (string, error) {
	path := shQuote(h.Repo)
	if rest, ok := strings.CutPrefix(h.Repo, "~/"); ok { // 別台的家目錄由那台自己展開
		path = `"$HOME"/` + shQuote(rest)
	}
	return l.cfg.on(ctx, h, "git -C "+path+" rev-parse --verify HEAD")
}

func (l liveHomes) Probe(ctx context.Context, h Home, since time.Time) (Probe, error) {
	p, err := l.probe(ctx, h, since)
	if ctx.Err() != nil { // 是我們自己要停了，不是那個家怎麼了
		return Probe{}, ctx.Err()
	}
	return p, err
}

func (l liveHomes) probe(ctx context.Context, h Home, since time.Time) (Probe, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	h, err := h.located()
	if err != nil {
		return Probe{}, err
	}
	if h.Host != "" {
		if _, err := l.cfg.on(ctx, h, "true"); err != nil {
			return Probe{}, errUnreachable
		}
	}
	p := Probe{Since: since, At: l.now()}
	doctor := func(c *sdk.Client) error {
		res, err := sdk.NewSystemClient(c).Doctor(ctx, &sdk.SystemDoctorRequest{})
		if err != nil {
			return err
		}
		p.Version, p.Errors = "", nil
		for _, d := range res.Checks {
			if d.ID == versionCheck {
				p.Version = strings.TrimPrefix(d.Detail, versionPrefix)
			}
			if !d.Ok && d.Severity == sdk.DoctorSeverityError {
				p.Errors = append(p.Errors, d.ID)
			}
		}
		return nil
	}
	if err = l.cfg.dial(ctx, h, doctor); err != nil && h.Host != "" && pause(ctx, sshPause) { // 可能只是 ssh 中途斷了
		if _, on := l.cfg.on(ctx, h, "true"); on != nil {
			return Probe{}, errUnreachable
		}
		err = l.cfg.dial(ctx, h, doctor)
	}
	if err != nil {
		p.Down = true
		return p, nil
	}
	sort.Strings(p.Errors)
	if p.Board, err = l.board(ctx, h); err != nil {
		return p, err
	}
	p.Logs, err = l.logs(ctx, h, since)
	return p, err
}

// board：看板首頁要回 200。網址是從那台自己看的（例如 http://127.0.0.1:<port>/）。
func (l liveHomes) board(ctx context.Context, h Home) (bool, error) {
	if h.BoardURL == "" {
		return true, nil // 這個家沒有看板
	}
	if h.Host != "" {
		out, err := l.cfg.on(ctx, h, "curl -s -o /dev/null -m 10 -w '%{http_code}' "+shQuote(h.BoardURL))
		if errors.Is(err, errUnreachable) {
			return false, err
		}
		return err == nil && out == "200", nil
	}
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(call, http.MethodGet, h.BoardURL, nil)
	if err != nil {
		return false, nil
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, nil
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	return res.StatusCode == http.StatusOK, nil
}

// logs 是 since 之後每一筆錯誤紀錄的時間。只拿每行的時間與等級，不把紀錄內容搬過來。
func (l liveHomes) logs(ctx context.Context, h Home, since time.Time) (stamps []time.Time, err error) {
	for day := since.In(l.cfg.loc); !day.After(l.now().In(l.cfg.loc).AddDate(0, 0, 1)); day = day.AddDate(0, 0, 1) {
		name := filepath.Join(h.LogDir, day.Format("2006-01-02"))
		files := shQuote(name+".1.jsonl") + " " + shQuote(name+".jsonl") // 太大時會輪替出 .1
		out, err := l.cfg.on(ctx, h, `for f in `+files+`; do [ -f "$f" ] && grep '"level":"ERROR"' "$f" | cut -c1-80; done; true`)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(strings.NewReader(out))
		for sc.Scan() {
			if at, ok := logTime(sc.Text()); ok && at.After(since) {
				stamps = append(stamps, at)
			}
		}
	}
	sort.Slice(stamps, func(i, j int) bool { return stamps[i].Before(stamps[j]) })
	return stamps[max(0, len(stamps)-keepStamps):], nil
}

var logTimeRE = regexp.MustCompile(`"time":"([^"]+)"`)

func logTime(line string) (time.Time, bool) {
	m := logTimeRE.FindStringSubmatch(line)
	if m == nil {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, m[1])
	return at, err == nil
}

const (
	talkRoom = "ship-check"
	talkBody = "［上線檢查］這是上線程式在確認對話收得到、回得了。請只回「收到」兩個字，不用做別的事。"
)

var talkWait, talkEvery = 6 * time.Minute, 3 * time.Second

func (l liveHomes) Talk(ctx context.Context, h Home, key string) error {
	return l.cfg.dial(ctx, h, func(c *sdk.Client) error {
		sessions, bus := sdk.NewSessionClient(c), sdk.NewBusClient(c)
		call, cancel := context.WithTimeout(ctx, talkWait)
		defer cancel()
		if _, err := sessions.Open(call, &sdk.SessionOpenRequest{Name: talkRoom, Agent: h.Agent, Kind: sdk.SessionKindTemp, Topic: "上線檢查", By: &sdk.Actor{Name: "system"}}); err != nil {
			return fmt.Errorf("開不了測試對話：%w", err)
		}
		defer func() {
			end, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer stop()
			_, _ = sessions.Close(end, &sdk.SessionCloseRequest{Name: talkRoom}) // 關不掉也會自己閒置關掉
		}()
		sent, err := bus.Send(call, &sdk.BusSendRequest{From: "system", To: talkRoom, Kind: sdk.EnvelopeKindRoutine, Body: talkBody, IdempotencyKey: key})
		if err != nil {
			return fmt.Errorf("送不出測試的話：%w", err)
		}
		for {
			got, err := bus.Get(call, &sdk.BusGetRequest{ID: sent.Envelope.ID})
			if err == nil {
				switch got.Envelope.Lifecycle {
				case sdk.LifecycleReplied:
					return nil
				case sdk.LifecycleFailed, sdk.LifecycleInterrupted:
					return fmt.Errorf("測試的話送到了但沒有回完")
				}
			}
			select {
			case <-call.Done():
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fmt.Errorf("等了 %s 分鐘，測試對話沒有回", strconv.Itoa(int(talkWait.Minutes())))
			case <-time.After(talkEvery):
			}
		}
	})
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// baseline 是部署前的樣子：前一小時的錯誤紀錄、doctor、看板，還有測試對話會不會回（ctx 停了不算沒有回）。
func baseline(ctx context.Context, homes Homes, h Home, now time.Time, key string) (Probe, error) {
	p, err := homes.Probe(ctx, h, now.Add(-time.Hour))
	if err != nil || p.Down {
		return p, err
	}
	p.Talk = homes.Talk(ctx, h, key) == nil
	return p, ctx.Err()
}
