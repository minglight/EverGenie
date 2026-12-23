package ship

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/minglight/evergenie/packages/official/admin/internal/run"
)

const usage = `用法：
  evergenie-ship submit --task DEV-n --branch <分支> --repo <路徑> --summary <一句話> [--shot <截圖>]…   交件
  evergenie-ship status [--json|--history]                                                         看隊伍
  evergenie-ship pause [--reason <原因>]     先不要自動上線（已經上去的照樣看著、壞了照樣退）
  evergenie-ship resume                      繼續；停下來等人處理的也用這個接著做
  evergenie-ship undo <編號> [--reason <原因>]  退掉一件（還沒上線的就取消）
  evergenie-ship keep <編號> [--reason <原因>]  正在上的那一件到此為止：留在已經上的家，不上其他家
  evergenie-ship publish [--dry-run]                         推到公開的那份（平常每週自動做）
  evergenie-ship serve                       常駐（由 launchd 開）
  evergenie-ship install [--engine <執行檔>] [--root <資料夾>]   裝起來；--root 試跑，不碰 launchctl
每個指令都可以加 --config <檔>，預設 ~/.evergenie-release/ship.json。怎麼用、出事怎麼辦：ai_docs/runbooks/ship.md
`

var (
	taskRE   = regexp.MustCompile(`^[A-Z][A-Z0-9]*-[0-9]+$`)
	branchRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
)

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

// Main 是 evergenie-ship 的進入點，回結束碼：0 好；1 沒做成；2 用法不對。
func Main(ctx context.Context, args []string, self string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	conf := fs.String("config", DefaultConfigPath(), "")
	var it Item
	var shots list
	var asJSON, history, dry bool
	var reason, engine, root string
	switch cmd {
	case "submit":
		fs.StringVar(&it.Task, "task", "", "")
		fs.StringVar(&it.Branch, "branch", "", "")
		fs.StringVar(&it.Repo, "repo", "", "")
		fs.StringVar(&it.Summary, "summary", "", "")
		fs.Var(&shots, "shot", "")
	case "status":
		fs.BoolVar(&asJSON, "json", false, "")
		fs.BoolVar(&history, "history", false, "")
	case "pause", "undo", "keep":
		fs.StringVar(&reason, "reason", "", "")
	case "publish":
		fs.BoolVar(&dry, "dry-run", false, "")
	case "install":
		fs.StringVar(&engine, "engine", "", "")
		fs.StringVar(&root, "root", "", "")
	case "resume", "serve":
	default:
		fmt.Fprintf(stderr, "不認得的指令：%s\n\n%s", cmd, usage)
		return 2
	}
	var rest []string
	for left := args[1:]; ; { // 編號與旗標誰先誰後都收
		if err := fs.Parse(left); err != nil {
			fmt.Fprintf(stderr, "參數不對：%v\n\n%s", err, usage)
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		rest, left = append(rest, fs.Arg(0)), fs.Args()[1:]
	}
	want := 0
	if cmd == "undo" || cmd == "keep" {
		want = 1
	}
	if len(rest) != want {
		fmt.Fprintf(stderr, "參數不對。\n\n%s", usage)
		return 2
	}
	if cmd == "install" {
		return report(stderr, Install{Self: self, Engine: engine, Root: root, Path: os.Getenv("PATH"), Out: stdout}.Run())
	}
	cfg, err := LoadConfig(*conf)
	if err != nil {
		return report(stderr, err)
	}
	store := Store{cfg.Root()}
	s := New(cfg, self, stdout)
	switch cmd {
	case "submit":
		it.Shots = shots
		err = submit(ctx, s, &it, stdout)
	case "status":
		err = status(s, asJSON, history, stdout)
	case "pause":
		if err = store.SetPause(Pause{Kind: pauseOwner, Reason: reason, At: s.Now()}); err == nil {
			fmt.Fprintln(stdout, "停了：交進來的只排隊、不上線。已經上去的照樣看著，壞了照樣退回。繼續用 evergenie-ship resume")
		}
	case "resume":
		var left *Pause
		if left, err = store.Resume(); err == nil && left != nil {
			fmt.Fprintln(stdout, "等人處理的解除了，但還停著——"+pauseText(left)+"。要全部繼續就再打一次 evergenie-ship resume")
		} else if err == nil {
			fmt.Fprintln(stdout, "繼續了")
		}
	case "undo":
		err = request(s, KindUndo, rest[0], reason, stdout)
	case "keep":
		err = request(s, KindKeep, rest[0], reason, stdout)
	case "publish":
		var res PublishResult
		if res, err = s.Publish(ctx, dry); err == nil {
			switch {
			case res.Pushed:
				fmt.Fprintln(stdout, "推好了："+res.Text)
			case dry:
				fmt.Fprintln(stdout, "檢查都過，沒有推（--dry-run）："+res.Text)
			default:
				fmt.Fprintln(stdout, res.Text)
			}
		}
	case "serve":
		err = s.Serve(ctx)
	}
	return report(stderr, err)
}

func report(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, tilde(err.Error()))
	return 1
}

func submit(ctx context.Context, s *Ship, it *Item, out io.Writer) error {
	it.Summary = strings.TrimSpace(it.Summary)
	switch {
	case !taskRE.MatchString(it.Task):
		return errors.New("--task 要寫單號，例如 DEV-12")
	case !branchRE.MatchString(it.Branch) || strings.Contains(it.Branch, ".."):
		return errors.New("--branch 要寫分支名")
	case it.Summary == "" || strings.ContainsAny(it.Summary, "\r\n") || len([]rune(it.Summary)) > 120:
		return errors.New("--summary 要寫一句話（一行、120 字以內）；它會變成公開的 commit 訊息，不要寫私人的事")
	}
	path, err := filepath.Abs(expand(it.Repo))
	if err != nil || it.Repo == "" {
		return errors.New("--repo 要寫分支所在的 repo 資料夾")
	}
	it.Repo = path
	r := repo{dir: path}
	if it.SHA, err = r.rev(ctx, "refs/heads/"+it.Branch); err != nil {
		return fmt.Errorf("在 %s 找不到分支 %s", path, it.Branch)
	}
	if head, err := r.run(ctx, "rev-parse", "--abbrev-ref", "HEAD"); err == nil && head == it.Branch {
		if dirty, err := r.run(ctx, "status", "--porcelain"); err != nil || dirty != "" {
			return errors.New("這個分支還有沒 commit 的改動，先 commit 再交（交件只認 commit）")
		}
	}
	for i, f := range it.Shots {
		if it.Shots[i], err = filepath.Abs(expand(f)); err != nil {
			return err
		}
		if info, err := os.Stat(it.Shots[i]); err != nil || info.IsDir() || !mediaRE.MatchString(f) {
			return fmt.Errorf("--shot 要是一張圖片：%s", f)
		}
	}
	items, err := s.Store.List()
	if err != nil {
		return err
	}
	for _, o := range items {
		if o.SHA == it.SHA && !o.State.final() {
			return fmt.Errorf("這個 commit 已經交過了，是第 %d 件（%s）", o.ID, stateWords[o.State])
		}
	}
	it.Kind = KindChange
	if err := add(s, it); err != nil {
		return err
	}
	fmt.Fprintf(out, "收到，第 %d 件（commit %s）。之後再改要重新交；看進度用 evergenie-ship status\n", it.ID, short(it.SHA))
	if p := s.Store.Paused(); p != nil {
		fmt.Fprintln(out, "現在停著，會先排隊："+pauseText(p))
	}
	return nil
}

// request 交一件「退掉」或「到此為止」。
func request(s *Ship, kind, arg, reason string, out io.Writer) error {
	id, err := strconv.Atoi(arg)
	if err != nil {
		return fmt.Errorf("%[1]s 後面要寫編號，例如 evergenie-ship %[1]s 12", kind)
	}
	if _, err := s.Store.Get(id); err != nil {
		return err
	}
	if reason = strings.TrimSpace(reason); reason == "" {
		if reason = fmt.Sprintf("退掉第 %d 件", id); kind == KindKeep { // 沒說是誰、為什麼就照實寫：這句會進公開的 commit 訊息
			reason = "人手接著處理"
		}
	}
	if strings.ContainsAny(reason, "\r\n") || len([]rune(reason)) > 120 {
		return errors.New("--reason 要寫一句話（一行、120 字以內）；它會變成公開的 commit 訊息")
	}
	it := &Item{Kind: kind, Undo: id, Summary: reason}
	if err := add(s, it); err != nil {
		return err
	}
	fmt.Fprintln(out, "收到，"+it.title())
	if victim, err := s.Store.Get(id); err == nil && kind == KindUndo && victim.State == StateDone {
		if p := s.Store.Paused(); p != nil {
			fmt.Fprintln(out, "那一件已經走完了，退掉它要往正本寫、再部署一輪；現在停著，解除之後才會退："+pauseText(p))
		}
	}
	return nil
}

func add(s *Ship, it *Item) error {
	now := s.Now()
	it.State, it.Created, it.Since = StateQueued, now, now
	it.History = []Step{{At: now, State: StateQueued}}
	return s.Store.Add(it)
}

func pauseText(p *Pause) string {
	what := "有人叫停"
	if p.Kind == pauseStuck {
		what = "停下來等人處理"
	}
	if p.Reason != "" {
		what += "：" + p.Reason
	}
	return what
}

func status(s *Ship, asJSON, history bool, out io.Writer) error {
	items, err := s.Store.List()
	if err != nil {
		return err
	}
	memo := s.Store.Memo()
	var beat run.ShipBeat
	_ = readJSON(filepath.Join(s.Store.Root, run.ShipBeatName), &beat)
	waiting, bad := s.unsent()
	running := false
	if unlock, err := s.Store.lock("serve.lock", false); errors.Is(err, errLocked) {
		running = true
	} else if err == nil {
		unlock()
	}
	var show []*Item
	for _, it := range items {
		if history || !it.State.final() {
			show = append(show, it)
		}
	}
	if asJSON {
		if show == nil {
			show = []*Item{}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"mode": s.Cfg.Mode, "running": running, "paused": s.Store.Paused(), "streak": memo.Streak, "publish": memo.PublishResult, "items": show,
			"beat": beat.At, "running_mode": beat.Mode, "warning": s.Cfg.lonely(), "unsent": waiting, "unsendable": bad})
	}
	state := "在跑"
	if !running {
		state = "沒有在跑"
	}
	fmt.Fprintf(out, "上線程式%s；模式 %s；連續 %d 件上線沒退版\n", state, s.Cfg.Mode, memo.Streak)
	if !beat.At.IsZero() {
		fmt.Fprintln(out, "最後心跳："+beat.At.In(s.Cfg.loc).Format("01-02 15:04"))
	}
	if running && beat.Mode != s.Cfg.Mode {
		now := beat.Mode
		if now == "" {
			now = "不知道（它讀不懂設定檔，先停著）"
		}
		fmt.Fprintf(out, "執行中的那支現在的模式：%s（設定剛改的話，它下一步就會換；心跳一分鐘才更新一次）\n", now)
	}
	if why := s.Cfg.lonely(); why != "" {
		fmt.Fprintln(out, why)
	}
	if waiting > 0 {
		fmt.Fprintf(out, "有 %d 則通知送不出去，會一直試（每個家都送不到：%s）\n", waiting, tilde(s.outbox()))
	}
	if bad > 0 {
		fmt.Fprintf(out, "有 %d 則通知檔壞了，不會再送：%s/*.bad\n", bad, tilde(s.outbox()))
	}
	for _, kind := range []string{pauseStuck, pauseOwner} {
		if p := s.Store.pause(kind); p != nil {
			fmt.Fprintln(out, "停著——"+pauseText(p))
		}
	}
	if memo.PublishResult != "" {
		fmt.Fprintln(out, "公開推送："+memo.PublishResult)
	}
	if len(show) == 0 {
		fmt.Fprintln(out, "隊伍是空的")
	}
	for _, it := range show {
		grade := ""
		if it.Grade != "" {
			grade = "，" + gradeWords[it.Grade] + "級"
		}
		fmt.Fprintf(out, "%s：%s%s（%s）\n", it.title(), stateWords[it.State], grade, it.Since.In(s.Cfg.loc).Format("01-02 15:04"))
		for _, note := range []string{it.Note, it.Waited} {
			if note != "" {
				fmt.Fprintln(out, "    "+strings.ReplaceAll(note, "\n", "\n    "))
			}
		}
	}
	return nil
}
