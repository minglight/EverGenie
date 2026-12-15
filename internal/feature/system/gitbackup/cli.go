package gitbackup

import (
	"fmt"
	"strings"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/app/cmdline"
	"github.com/minglight/evergenie/sdk"
)

const cliUsage = "用法：evergenie backup git status | remote <網址>|--clear | prune text|media --yes"

// Commands 登記 git 備份的指令（套件層級；指令行程只是 client）：backup git status|remote|prune（GBK-6）。
// 頂層 backup 的用法說明寫在 settings 的 backup list 那一筆。
func Commands() map[string]app.Command {
	return map[string]app.Command{"backup git": {Run: cliGit}}
}

func cliGit(e *cmdline.Env, args []string) error {
	if len(args) == 0 {
		return cliStatus(e, nil)
	}
	switch args[0] {
	case "status":
		return cliStatus(e, args[1:])
	case "remote":
		return cliRemote(e, args[1:])
	case "prune":
		return cliPrune(e, args[1:])
	}
	return cmdline.Usagef("%s", cliUsage)
}

func client(e *cmdline.Env) sdk.BackupAPI { return sdk.NewBackupClient(e.Client) }

func cliStatus(e *cmdline.Env, args []string) error {
	if len(args) > 0 {
		return cmdline.Usagef("%s", cliUsage)
	}
	r, err := client(e).GitStatus(e.Ctx, &sdk.BackupGitStatusRequest{})
	if err != nil {
		return err
	}
	var b strings.Builder
	if r.Problem != "" {
		fmt.Fprintf(&b, "! %s\n", r.Problem)
	}
	repoLine := func(label string, g sdk.BackupGitRepo) {
		fmt.Fprintf(&b, "%s：最後一次記下 %s，%d 個檔，佔 %s", label, timeText(g.LastAt), g.Files, sizeText(g.Bytes))
		if g.Running {
			b.WriteString("（正在備份）")
		}
		b.WriteString("\n")
		if g.Error != "" {
			fmt.Fprintf(&b, "  ! %s\n", g.Error)
		}
		skip := func(n int32, ex []string, what string) {
			if n > 0 {
				fmt.Fprintf(&b, "  ! 有 %d 個%s：%s\n", n, what, strings.Join(ex, "、"))
			}
		}
		skip(g.SecretLike, g.SecretLikeExamples, "檔看起來像密鑰，沒放進備份")
		skip(g.TooBig, g.TooBigExamples, "檔太大沒放進文字備份")
		skip(g.Unreadable, g.UnreadableExamples, "檔或資料夾讀不到，沒放進備份")
	}
	repoLine("文字（筆記、設定、角色卡、自己的套件）", r.Text)
	repoLine("照片影片（只放在這台電腦）", r.Media)
	switch {
	case r.Remote == "":
		b.WriteString("遠端：沒設（文字的備份只放在這台電腦）\n")
	case r.RemoteUnconfirmed:
		fmt.Fprintf(&b, "遠端：%s（遠端被改過、還沒經過主人確認，先不推；主人確認用 backup git remote <同一個網址>）\n", r.Remote)
	case r.PushAt.IsZero():
		fmt.Fprintf(&b, "遠端：%s（還沒推過，下一次備份時推）\n", r.Remote)
	case r.PushOK:
		fmt.Fprintf(&b, "遠端：%s（%s 推成功）\n", r.Remote, timeText(r.PushAt))
	default:
		fmt.Fprintf(&b, "遠端：%s（%s 推不上去：%s）\n", r.Remote, timeText(r.PushAt), r.PushError)
	}
	if r.Pruning {
		b.WriteString("舊紀錄：正在清\n")
	} else if r.Reclaimable > 0 {
		fmt.Fprintf(&b, "照片的舊紀錄：清掉大約可以省 %s（backup git prune media --yes；刪掉的舊照片就找不回來了）\n", sizeText(r.Reclaimable))
	}
	if r.PruneResult != "" {
		fmt.Fprintf(&b, "上一次清舊紀錄（%s）：%s\n", timeText(r.PruneAt), r.PruneResult)
	}
	_, err = fmt.Fprint(e.Out, b.String())
	return err
}

func cliRemote(e *cmdline.Env, args []string) error {
	if len(args) != 1 {
		return cmdline.Usagef("用法：evergenie backup git remote <網址>   或   evergenie backup git remote --clear（不推）")
	}
	url := args[0]
	if url == "--clear" {
		url = ""
	} else if strings.HasPrefix(url, "-") {
		return cmdline.Usagef("用法：evergenie backup git remote <網址>   或   evergenie backup git remote --clear（不推）")
	}
	r, err := client(e).SetGitRemote(e.Ctx, &sdk.BackupSetGitRemoteRequest{Remote: url, By: &sdk.Actor{Name: e.By}})
	if err != nil {
		return err
	}
	if r.Remote == "" {
		_, err = fmt.Fprintln(e.Out, "好了：文字的備份不推出去，只放在這台電腦")
		return err
	}
	_, err = fmt.Fprintf(e.Out, "好了：文字的備份之後每小時推到 %s（照片影片不推）\n", r.Remote)
	return err
}

func cliPrune(e *cmdline.Env, args []string) error {
	o, err := cmdline.ParseOpts(args, nil, []string{"yes"}, cliUsage)
	if err != nil {
		return err
	}
	if len(o.Pos) != 1 || (o.Pos[0] != sdk.BackupGitText && o.Pos[0] != sdk.BackupGitMedia) {
		return cmdline.Usagef("用法：evergenie backup git prune text|media --yes")
	}
	kind := o.Pos[0]
	if !o.Flags["yes"] {
		msg := "清掉照片影片備份的舊紀錄之後只留現在這版，已經刪掉的舊照片就找不回來了。確定要做：加 --yes"
		if kind == sdk.BackupGitText {
			msg = "清掉文字備份的舊紀錄之後只留現在這版：以前的版本會不見；如果有推到遠端，遠端也會換成只剩現在這版。確定要做：加 --yes"
		}
		_, err := fmt.Fprintln(e.Out, msg)
		return err
	}
	if _, err := client(e).PruneGitHistory(e.Ctx, &sdk.BackupPruneGitHistoryRequest{Kind: kind, By: &sdk.Actor{Name: e.By}}); err != nil {
		return err
	}
	_, err = fmt.Fprintln(e.Out, "開始在背景清了；之後用 backup git status 看結果")
	return err
}

func timeText(t time.Time) string {
	if t.IsZero() {
		return "還沒有"
	}
	return t.Local().Format("2006-01-02 15:04")
}
