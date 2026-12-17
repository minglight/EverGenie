package priority

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

var (
	taipei = time.FixedZone("Asia/Taipei", 8*3600)
	now    = time.Date(2027, 1, 10, 12, 0, 0, 0, taipei)
)

func lv(s string) *sdk.PriorityLevel { v := sdk.PriorityLevel(s); return &v }

func TestComputeEffectiveValues(t *testing.T) {
	cases := []struct {
		name     string
		in       Input
		imp, urg sdk.PriorityLevel
		impAuto  bool
		urgAuto  bool
		tier     sdk.PriorityTier
	}{
		{"沒設、沒掛目標、沒到期：中中、沒有標籤", Input{Open: true}, "normal", "normal", false, false, ""},
		{"沒設但掛在這一期的目標：重要算高", Input{Open: true, CurrentGoal: true}, "high", "normal", true, false, sdk.PriorityTierImportant},
		{"設了低就不因目標變高", Input{Importance: "low", Open: true, CurrentGoal: true}, "low", "normal", false, false, ""},
		{"到期 24 小時內：緊急往上調成高", Input{Open: true, Due: now.Add(20 * time.Hour)}, "normal", "high", false, true, sdk.PriorityTierUrgent},
		{"已過期：緊急高", Input{Open: true, Due: now.Add(-time.Hour)}, "normal", "high", false, true, sdk.PriorityTierUrgent},
		{"7 天內：低往上調成中", Input{Urgency: "low", Open: true, Due: now.Add(3 * 24 * time.Hour)}, "normal", "normal", false, true, ""},
		{"到期只往上調、不往下：手動高、到期很遠還是高", Input{Urgency: "high", Open: true, Due: now.Add(30 * 24 * time.Hour)}, "normal", "high", false, false, sdk.PriorityTierUrgent},
		{"結束的不算到期：已過期但結束，緊急照手動（沒設＝中）", Input{Open: false, Due: now.Add(-time.Hour)}, "normal", "normal", false, false, ""},
		{"結束的沒有標籤", Input{Importance: "high", Urgency: "high", Open: false}, "high", "high", false, false, ""},
		{"重要高＋緊急高＝先做", Input{Importance: "high", Open: true, Due: now.Add(time.Hour)}, "high", "high", false, true, sdk.PriorityTierFirst},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := Compute(c.in, now, 7)
			if v.ImportanceEffective != c.imp || v.UrgencyEffective != c.urg || v.ImportanceAuto != c.impAuto || v.UrgencyAuto != c.urgAuto || v.Tier != c.tier {
				t.Fatalf("算出 %+v，要 重要 %s（自動 %v）緊急 %s（自動 %v）標籤 %q", v, c.imp, c.impAuto, c.urg, c.urgAuto, c.tier)
			}
		})
	}
}

func TestRankOrdersByScoreThenImportance(t *testing.T) {
	rank := func(imp, urg string) int32 {
		return Compute(Input{Importance: sdk.PriorityLevel(imp), Urgency: sdk.PriorityLevel(urg), Open: true}, now, 7).Rank
	}
	order := []int32{rank("high", "high"), rank("high", "normal"), rank("normal", "high"), rank("normal", "normal"), rank("low", "high"), rank("normal", "low"), rank("low", "low")}
	for i := 1; i < len(order); i++ {
		if order[i-1] >= order[i] {
			t.Fatalf("排序值要嚴格變大：%v", order)
		}
	}
	if order[0] != 0 {
		t.Fatalf("高高要排第一（0），得到 %d", order[0])
	}
}

func TestStaleDays(t *testing.T) {
	old := now.Add(-10 * 24 * time.Hour)
	cases := []struct {
		name string
		in   Input
		want int32
	}{
		{"重要高、沒到期、10 天沒動：沉了 10 天", Input{Importance: "high", Open: true, StaleStatus: true, UpdatedAt: old}, 10},
		{"6 天沒動還不算", Input{Importance: "high", Open: true, StaleStatus: true, UpdatedAt: now.Add(-6 * 24 * time.Hour)}, 0},
		{"有到期日的不算（到期會自己變急）", Input{Importance: "high", Open: true, StaleStatus: true, UpdatedAt: old, Due: now.Add(30 * 24 * time.Hour)}, 0},
		{"重要不是高不算", Input{Open: true, StaleStatus: true, UpdatedAt: old}, 0},
		{"掛在這一期目標（自動高）也算", Input{CurrentGoal: true, Open: true, StaleStatus: true, UpdatedAt: old}, 10},
		{"結束的不算", Input{Importance: "high", Open: false, StaleStatus: true, UpdatedAt: old}, 0},
		{"狀態不在算的範圍（例如待驗收）不算", Input{Importance: "high", Open: true, StaleStatus: false, UpdatedAt: old}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Compute(c.in, now, 7).StaleDays; got != c.want {
				t.Fatalf("stale_days = %d，要 %d", got, c.want)
			}
		})
	}
	if got := Compute(Input{Importance: "high", Open: true, StaleStatus: true, UpdatedAt: old}, now, 14).StaleDays; got != 0 {
		t.Fatalf("門檻設 14 天時 10 天不算，得到 %d", got)
	}
}

func TestStaleDaysSettingReadsNotifyToml(t *testing.T) {
	dir := t.TempDir()
	if got := StaleDaysSetting(dir); got != 7 {
		t.Fatalf("沒有設定檔要用預設 7，得到 %d", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "settings"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "settings", "notify.toml"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("[tasks]\nimportant_stale_days = 3\n")
	if got := StaleDaysSetting(dir); got != 3 {
		t.Fatalf("設 3 要讀到 3，得到 %d", got)
	}
	write("[tasks]\nimportant_stale_days = 0\n")
	if got := StaleDaysSetting(dir); got != 7 {
		t.Fatalf("不合理的值要用預設 7，得到 %d", got)
	}
	write("壞掉的 toml = [")
	if got := StaleDaysSetting(dir); got != 7 {
		t.Fatalf("壞檔要用預設 7，得到 %d", got)
	}
}

func TestChangeOwnerLock(t *testing.T) {
	// 主人設了 → priority_owner
	f, err := Change(Fields{}, lv("high"), nil, true)
	if err != nil || !f.Owner || f.Importance != "high" {
		t.Fatalf("主人設重要要記成主人設的：%+v %v", f, err)
	}
	// 秘書改成不同的值 → 擋
	if _, err := Change(f, lv("low"), nil, false); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("秘書改主人設的值要被擋，得到 %v", err)
	}
	// 秘書設緊急（主人沒設過緊急，但這筆是主人設的）也擋
	if _, err := Change(f, nil, lv("high"), false); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("主人設過的這筆，秘書改緊急也要被擋，得到 %v", err)
	}
	// 秘書寫同值放行
	if g, err := Change(f, lv("high"), nil, false); err != nil || g != f {
		t.Fatalf("秘書寫同值要放行：%+v %v", g, err)
	}
	// 主人清掉 → priority_owner 回 false，秘書之後可以設
	g, err := Change(f, lv(""), nil, true)
	if err != nil || g.Owner || g.Importance != "" {
		t.Fatalf("主人清掉要回到沒人設：%+v %v", g, err)
	}
	if h, err := Change(g, lv("low"), nil, false); err != nil || h.Owner || h.Importance != "low" {
		t.Fatalf("清掉後秘書可以設：%+v %v", h, err)
	}
	// 主人只送清掉（看板期限按鈕送 urgency ""）：秘書設的重要不被鎖成主人的
	sec := Fields{Importance: "high", Urgency: "high"}
	if k, err := Change(sec, nil, lv(""), true); err != nil || k.Owner || k.Importance != "high" || k.Urgency != "" {
		t.Fatalf("主人只清掉緊急，不該把秘書設的重要鎖住：%+v %v", k, err)
	}
	// 原本是主人設的，主人清掉其中一個：還有值就保留
	both := Fields{Importance: "high", Urgency: "low", Owner: true}
	if k, err := Change(both, nil, lv(""), true); err != nil || !k.Owner || k.Importance != "high" {
		t.Fatalf("主人設過的、清掉一個還有值要保留：%+v %v", k, err)
	}
	// 不合法的值
	if _, err := Change(Fields{}, lv("urgent"), nil, true); platform.CodeOf(err) != sdk.ErrorCodeInvalid {
		t.Fatalf("不合法的值要回欄位錯誤，得到 %v", err)
	}
}

func TestWriteReadRoundTrip(t *testing.T) {
	f := map[string]any{"importance": "low", "priority_owner": true}
	Write(f, Fields{Urgency: "high"})
	if _, ok := f["importance"]; ok {
		t.Fatal("清掉的重要要從欄位拿掉")
	}
	if _, ok := f["priority_owner"]; ok {
		t.Fatal("priority_owner 是 false 時不寫")
	}
	if got := Read(f); got != (Fields{Urgency: "high"}) {
		t.Fatalf("讀回 %+v", got)
	}
}

func TestReminderDuePrefersDueAt(t *testing.T) {
	at := now.Add(48 * time.Hour)
	due := now.Add(-time.Hour)
	if got := ReminderDue(&sdk.Reminder{At: at, DueAt: due}); !got.Equal(due) {
		t.Fatalf("有 due_at 要用 due_at，得到 %v", got)
	}
	if got := ReminderDue(&sdk.Reminder{At: at}); !got.Equal(at) {
		t.Fatalf("沒有 due_at 用 at，得到 %v", got)
	}
}

// schemas/task.md「重要與緊急」那段的規則要跟 CLI --help 印的 Rules 一字不差（DEV-179）。
func TestRulesMatchSchemaDoc(t *testing.T) {
	data, err := os.ReadFile("../../../../ai_docs/schemas/task.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	i := strings.Index(doc, "## 重要與緊急")
	if i < 0 {
		t.Fatal("schemas/task.md 找不到「重要與緊急」")
	}
	sec := doc[i:]
	start := strings.Index(sec, "```text\n")
	if start < 0 {
		t.Fatal("「重要與緊急」底下要有 ```text 區塊放規則")
	}
	body := sec[start+len("```text\n"):]
	body = body[:strings.Index(body, "```")]
	if body != Rules {
		t.Fatalf("schemas/task.md 的規則跟 priority.Rules 不一致：\n文件：\n%s\n程式：\n%s", body, Rules)
	}
}
