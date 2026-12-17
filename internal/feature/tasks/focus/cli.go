package focus

import (
	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/app/cmdline"
	"github.com/minglight/evergenie/sdk"
)

// Commands 是 `evergenie focus …` 的指令表（套件層級函式，不是 Module 的方法；只用 sdk 的 client 打 API，CLI-1）。
func Commands() map[string]app.Command {
	return map[string]app.Command{
		"focus list": {Usage: "focus list|add|remove|more   今天三件", Group: cmdline.GroupWork, Run: func(e *cmdline.Env, a []string) error {
			return cmdline.Each(e, a, cmdline.Spec{Help: help}, api(e).List, nil,
				func(r *sdk.FocusListResponse) ([]sdk.FocusItem, string) { return r.Items, "" })
		}},
		"focus add": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{ID: true, Help: help}, api(e).Add, func(r *sdk.FocusAddResponse) any { return r.Items })
		}},
		"focus remove": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{ID: true, Help: help}, api(e).Remove, func(r *sdk.FocusRemoveResponse) any { return r })
		}},
		"focus more": {Run: func(e *cmdline.Env, a []string) error {
			return cmdline.One(e, a, cmdline.Spec{Help: help}, api(e).More, func(r *sdk.FocusMoreResponse) any { return r })
		}},
	}
}

func api(e *cmdline.Env) sdk.FocusAPI { return sdk.NewFocusClient(e.Client) }

// help 是 focus 各指令 --help 後面的說明。
const help = `今天三件：主人今天真的要做的事，每天（家的時區）第一次看時照重要緊急挑最多 3 件，整天固定、做完的留著、不自動補。
  focus add <SEC-n|R-n>     主人說「今天要做這件」時放進來（沒做完的已經 3 件會被擋，請主人先換掉一件）；會重複的待辦不放。
  focus remove <SEC-n|R-n>  拿掉一件（今天不再挑它），自動補排序上的下一件；主人自己放的秘書不能拿掉。
  focus more                三件都做完了，照排序再挑一件。
不要自己決定主人今天做什麼：只有主人說了才放進來或拿掉。
`
