// Package priority 是任務單與待辦共用的重要緊急規則（DEV-179，說明卡 ai_docs/modules/tasks.md 的 TSK-31～TSK-34）：
// 欄位值的檢查、主人設過的秘書不能改、讀的時候算實際值與排序、首頁「今天三件」的候選與排序（每天固定的名單在 tasks/focus）。沒有 Module（同 tasks/attach）。
// 只認得 sdk 的型別，不讀檔以外的東西、不呼叫別的模組；時間一律由呼叫端給（可注入的時鐘、家的時區）。
package priority

import (
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// Rules 是設定重要、緊急的規則（schema task／reminder、CLI --help、看板說明三處一致）。
const Rules = `重要＝做不做、做得好不好影響多大（--importance，拿不準就不設）：
  high（高）：跟這一期的目標有關，或影響健康、家人、收入、對外的承諾；沒做會有實際損失。
  normal（中，預設）：該做、有價值，晚一點或做得普通損失不大。
  low（低）：做了比較好，不做也沒關係。
緊急＝多快要處理，通常不用設（--urgency）：有到期日的會自動算（24 小時內＝高、7 天內＝中，只往上調）。
  沒有到期日但有人或系統正在等、正在壞，才手動設高；確定可以慢慢來設低。
誰設：主人隨時可以改；秘書知道期限就填到期日，跟這一期目標有關的掛上去（--goal）；主人設過的秘書不改。
`

// DefaultStaleDays 是「重要的事放了幾天算沉下去」的預設門檻（settings/notify.toml 的 tasks.important_stale_days）。
const DefaultStaleDays = 7

// StaleDaysSetting 讀 settings/notify.toml 的 [tasks] important_stale_days；沒有檔、沒有欄位、值不合理（不是 1～365）
// 或檔案壞了都回預設 7（看板的通知設定會原樣保留這一欄，壞檔由 tasks 的跟進設定那邊記 WARN）。
func StaleDaysSetting(home string) int {
	if home == "" {
		return DefaultStaleDays
	}
	data, err := os.ReadFile(filepath.Join(home, "settings", "notify.toml"))
	if err != nil {
		return DefaultStaleDays
	}
	var cfg struct {
		Tasks struct {
			Important *int `toml:"important_stale_days"`
		} `toml:"tasks"`
	}
	if _, err := toml.Decode(string(data), &cfg); err != nil || cfg.Tasks.Important == nil {
		return DefaultStaleDays
	}
	if n := *cfg.Tasks.Important; n >= 1 && n <= 365 {
		return n
	}
	return DefaultStaleDays
}

// Valid 檢查存檔的值：空字串（沒設／清掉）或高、中、低；不對回欄位錯誤。
func Valid(field string, v sdk.PriorityLevel) error {
	switch v {
	case "", sdk.PriorityLevelHigh, sdk.PriorityLevelNormal, sdk.PriorityLevelLow:
		return nil
	}
	return platform.Invalid(field, "重要、緊急只能是 high（高）、normal（中）、low（低），清掉給空字串")
}

// OwnerLocked 是秘書想改主人設的值時的錯誤。
func OwnerLocked() error {
	return platform.Forbidden("這筆的重要／緊急是主人設的，要改先問主人")
}

// Fields 是存檔欄位 importance、urgency、priority_owner 的讀寫（任務單與待辦的 vault 欄位同名）。
type Fields struct {
	Importance, Urgency sdk.PriorityLevel
	Owner               bool
}

// Change 套用一次修改（nil＝不動、空字串＝清掉），照誰改的決定 priority_owner：
//   - 秘書：主人設過（Owner）而且要改成跟現在不同的值 → OwnerLocked；寫同值放行；Owner 不變。
//   - 主人：這次送了非空的值 → Owner＝true；原本是 true 的保留；改完兩個都是沒設 → Owner＝false。
//     主人只送清掉（例如看板按期限按鈕送 urgency ""）不會把秘書設的重要鎖成主人的。
func Change(cur Fields, importance, urgency *sdk.PriorityLevel, owner bool) (Fields, error) {
	if importance == nil && urgency == nil {
		return cur, nil
	}
	if importance != nil {
		if err := Valid("importance", *importance); err != nil {
			return cur, err
		}
	}
	if urgency != nil {
		if err := Valid("urgency", *urgency); err != nil {
			return cur, err
		}
	}
	next := cur
	if importance != nil {
		next.Importance = *importance
	}
	if urgency != nil {
		next.Urgency = *urgency
	}
	if !owner {
		if cur.Owner && (next.Importance != cur.Importance || next.Urgency != cur.Urgency) {
			return cur, OwnerLocked()
		}
		return next, nil
	}
	sentValue := (importance != nil && *importance != "") || (urgency != nil && *urgency != "")
	next.Owner = (sentValue || cur.Owner) && (next.Importance != "" || next.Urgency != "")
	return next, nil
}

// Write 把 Fields 寫進 vault 欄位（沒設的拿掉；priority_owner 只在 true 時寫，舊檔不多一欄）。
func Write(f map[string]any, v Fields) {
	set := func(k string, val sdk.PriorityLevel) {
		if val == "" {
			delete(f, k)
		} else {
			f[k] = string(val)
		}
	}
	set("importance", v.Importance)
	set("urgency", v.Urgency)
	if v.Owner {
		f["priority_owner"] = true
	} else {
		delete(f, "priority_owner")
	}
}

// Read 從 vault 欄位讀 Fields。
func Read(f map[string]any) Fields {
	s := func(k string) sdk.PriorityLevel { v, _ := f[k].(string); return sdk.PriorityLevel(v) }
	owner, _ := f["priority_owner"].(bool)
	return Fields{Importance: s("importance"), Urgency: s("urgency"), Owner: owner}
}

// Input 是算實際值要的東西：存檔的值、到期時間（零值＝沒有）、還沒結束、算不算「沉下去」的狀態、最後更新時間、
// 有沒有掛在現在這一期的期間目標。
type Input struct {
	Importance, Urgency sdk.PriorityLevel
	Due                 time.Time
	Open                bool
	StaleStatus         bool // 任務單：待做、進行中、等你、等外部；待辦：待辦、進行中
	UpdatedAt           time.Time
	CurrentGoal         bool
}

// View 是讀的時候算出來的欄位（sdk.Task、sdk.Reminder 的同名欄位）。
type View struct {
	ImportanceEffective sdk.PriorityLevel
	ImportanceAuto      bool
	UrgencyEffective    sdk.PriorityLevel
	UrgencyAuto         bool
	Rank                int32
	Tier                sdk.PriorityTier
	StaleDays           int32
}

func score(l sdk.PriorityLevel) int {
	switch l {
	case sdk.PriorityLevelHigh:
		return 2
	case sdk.PriorityLevelLow:
		return 0
	}
	return 1
}

// DueUrgency 照到期時間算的緊急：已過期或 24 小時內＝高、7 天內＝中；其他、沒有到期時間＝空（不影響）。
func DueUrgency(due, now time.Time) sdk.PriorityLevel {
	if due.IsZero() {
		return ""
	}
	switch left := due.Sub(now); {
	case left <= 24*time.Hour:
		return sdk.PriorityLevelHigh
	case left <= 7*24*time.Hour:
		return sdk.PriorityLevelNormal
	}
	return ""
}

// Compute 算實際值。staleAfter 是「沉下去」的門檻天數（StaleDaysSetting）。
func Compute(in Input, now time.Time, staleAfter int) View {
	var v View
	switch {
	case in.Importance != "":
		v.ImportanceEffective = in.Importance
	case in.CurrentGoal:
		v.ImportanceEffective, v.ImportanceAuto = sdk.PriorityLevelHigh, true
	default:
		v.ImportanceEffective = sdk.PriorityLevelNormal
	}
	// 手動沒設一律當中（沒設又沒到期日當低會讓舊資料全部變低）；照到期算的只往上調。
	v.UrgencyEffective = in.Urgency
	if v.UrgencyEffective == "" {
		v.UrgencyEffective = sdk.PriorityLevelNormal
	}
	if in.Open {
		if due := DueUrgency(in.Due, now); due != "" && score(due) > score(v.UrgencyEffective) {
			v.UrgencyEffective, v.UrgencyAuto = due, true
		}
	}
	imp, urg := score(v.ImportanceEffective), score(v.UrgencyEffective)
	// 分數高在前、同分重要高在前：分數 0～4、重要 0～2，rank 0～14，跟哪一台算無關。
	v.Rank = int32((4-(imp+urg))*3 + (2 - imp))
	if in.Open {
		switch {
		case imp == 2 && urg == 2:
			v.Tier = sdk.PriorityTierFirst
		case imp == 2:
			v.Tier = sdk.PriorityTierImportant
		case urg == 2:
			v.Tier = sdk.PriorityTierUrgent
		}
	}
	if staleAfter <= 0 {
		staleAfter = DefaultStaleDays
	}
	if in.Open && in.StaleStatus && imp == 2 && in.Due.IsZero() && !in.UpdatedAt.IsZero() {
		if days := int32(now.Sub(in.UpdatedAt) / (24 * time.Hour)); days >= int32(staleAfter) {
			v.StaleDays = days
		}
	}
	return v
}

// ApplyTask 把算出來的值放進任務單。
func ApplyTask(t *sdk.Task, v View) {
	t.ImportanceEffective, t.ImportanceAuto = v.ImportanceEffective, v.ImportanceAuto
	t.UrgencyEffective, t.UrgencyAuto = v.UrgencyEffective, v.UrgencyAuto
	t.PriorityRank, t.PriorityTier, t.StaleDays = v.Rank, v.Tier, v.StaleDays
}

// ApplyReminder 把算出來的值放進待辦。
func ApplyReminder(r *sdk.Reminder, v View) {
	r.ImportanceEffective, r.ImportanceAuto = v.ImportanceEffective, v.ImportanceAuto
	r.UrgencyEffective, r.UrgencyAuto = v.UrgencyEffective, v.UrgencyAuto
	r.PriorityRank, r.PriorityTier, r.StaleDays = v.Rank, v.Tier, v.StaleDays
}

// ReminderDue 是待辦的到期時間：due_at（被延後前原本該做的時間）有值用它，否則用 at。
func ReminderDue(r *sdk.Reminder) time.Time {
	if !r.DueAt.IsZero() {
		return r.DueAt
	}
	return r.At
}
