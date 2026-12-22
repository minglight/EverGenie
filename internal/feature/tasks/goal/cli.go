package goal

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/app/cmdline"
	"github.com/minglight/evergenie/sdk"
)

// Commands 是 `evergenie goal …` 的指令表（套件層級函式，不是 Module 的方法）：
// 指令行程只是 client，不建 Module、不啟動任何東西，只用 sdk 的 client 打 API（CLI-1）。
func Commands() map[string]app.Command {
	return map[string]app.Command{
		"goal propose": {Usage: "goal propose|add|periods|show|list|planbook|done|withdraw", Group: cmdline.GroupWork, Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{}, api(e).Propose,
				func(r *sdk.GoalsProposeResponse) any { return r.Goal })
		}},
		// 期間目標（DEV-179）：goal add --period 2027-01 --text … --criteria …；秘書替主人記加 --from_owner。
		"goal add": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{Help: periodHelp}, api(e).Create,
				func(r *sdk.GoalsCreateResponse) any { return r.Goal })
		}},
		"goal periods": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{Help: "列出現在的年、季、月期間目標（current）與各自底下沒結束的任務單、待辦數，\n加上期間過了還沒結的（overdue：月初問主人做到了沒）。\n"}, api(e).Periods,
				func(r *sdk.GoalsPeriodsResponse) any { return r })
		}},
		"goal show":     {Run: show},
		"goal planbook": {Run: planbook},
		"goal list": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.Each(e, a, cmdline.Spec{Rename: map[string]string{"state": "states"}}, api(e).List, nil,
				func(r *sdk.GoalsListResponse) ([]sdk.Goal, string) { return r.Goals, "" })
		}},
		"goal done": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{ID: true}, api(e).Done, func(r *sdk.GoalsDoneResponse) any { return r.Goal })
		}},
		"goal withdraw": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{ID: true}, api(e).Withdraw, func(r *sdk.GoalsWithdrawResponse) any { return r.Goal })
		}},
	}
}

func api(e *cmdline.Env) sdk.GoalsAPI { return sdk.NewGoalsClient(e.Client) }

// periodHelp 是 goal add --help 的說明（DEV-179）。
const periodHelp = `期間目標：--period 2027（年）、2027-Q1（季）、2027-01（月），--text 寫主人的原話（一句話就好），
--criteria 寫怎樣算達成（一定要有）；標題沒給用原話第一行。同一期可以有好幾個：不同方向（例如工作、生活）分開記，一個方向一個。
--agents <職位> 標負責秘書（可重複，選填）：只是標示，主人篩選她時看得到；不傳話、不限制單派給誰。秘書記的沒給就標自己。
秘書替主人記：原話和「怎樣算達成」都照抄主人在對話裡說的，加 --from_owner，直接生效；主人沒說怎樣算達成就先問他，不要自己定。
一般的 Goal（不帶 --period）只有主人能直接開，秘書用 goal propose。
`

// show 印 Goal 的原文、驗收條件、狀態（含負責的秘書）與 Planbook 純文字。
func show(e *cmdline.Env, a []string) error {
	p, err := cmdline.Prepare[sdk.GoalsGetRequest](e, a, cmdline.Spec{ID: true})
	if err != nil {
		return err
	}
	resp, err := api(e).Get(e.Ctx, p.Req)
	if err != nil {
		return err
	}
	g := resp.Goal
	if g == nil {
		return fmt.Errorf("沒有找到這個 Goal")
	}
	_, err = fmt.Fprintf(e.Out, "【原文】%s　%s\n%s\n\n【驗收條件】\n%s\n\n【狀態】%s\n【負責】%s\n\n【Planbook】\n%s\n", g.ID, g.Title, g.Text, g.Criteria, g.State, strings.Join(agentsOf(g), "、"), g.Planbook)
	return err
}

// planbook 改 Planbook 內文：--body 直接給，或 --file 讀檔（- 表示標準輸入）。
func planbook(e *cmdline.Env, a []string) error {
	a, file, hasFile := takeFlag(a, "file")
	p, err := cmdline.Prepare[sdk.GoalsUpdatePlanbookRequest](e, a, cmdline.Spec{ID: true})
	if err != nil {
		return err
	}
	switch {
	case hasFile && p.Set["body"]:
		return cmdline.Usagef("--file 和 --body 只能給一個")
	case !hasFile && !p.Set["body"]:
		return cmdline.Usagef("用法：evergenie goal planbook <GOAL-n> --file <路徑>|--body <文字> --note <一句話>")
	case hasFile:
		var data []byte
		if file == "-" {
			data, err = io.ReadAll(e.In)
		} else if err = cmdline.CheckLocalFile(file); err == nil {
			data, err = os.ReadFile(file)
		}
		if err != nil {
			return fmt.Errorf("讀不到 %s：%w", file, err)
		}
		p.Req.Body = string(data)
	}
	return cmdline.Send(e, p, api(e).UpdatePlanbook, func(r *sdk.GoalsUpdatePlanbookResponse) any { return r.Goal })
}

// takeFlag 把 --name 值（或 --name=值）從參數中取出；最後一個值為準。
func takeFlag(args []string, name string) (rest []string, val string, found bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--":
			return append(rest, args[i:]...), val, found
		case args[i] == "--"+name && i+1 < len(args):
			val, found = args[i+1], true
			i++
		case strings.HasPrefix(args[i], "--"+name+"="):
			val, found = strings.TrimPrefix(args[i], "--"+name+"="), true
		default:
			rest = append(rest, args[i])
		}
	}
	return rest, val, found
}
