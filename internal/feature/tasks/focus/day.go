package focus

import (
	"slices"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/feature/tasks/priority"
	"github.com/minglight/evergenie/sdk"
)

// 一天的名單（純資料與規則，不碰檔案與時鐘；service.go 包鎖、讀寫檔）。

// entry 是名單上的一件：只記是哪一件、怎麼進來的、誰放的；顯示的資料每次從任務單、待辦現讀。
type entry struct {
	Kind sdk.FocusKind `json:"kind"`
	ID   string        `json:"id"`
	How  sdk.FocusHow  `json:"how"`
	By   string        `json:"by,omitempty"` // 放進來的人（how: owner 才有；主人是 owner(…)，秘書照主人的話放的是她的職位 id）
}

func (e entry) key() string { return key(e.Kind, e.ID) }

func key(kind sdk.FocusKind, id string) string { return string(kind) + ":" + id }

// day 是今天的名單：Date 是家的時區的日期（YYYY-MM-DD），換日就重挑；Skipped 是今天換掉的（今天不再挑它）。
type day struct {
	Date    string   `json:"date"`
	Items   []entry  `json:"items"`
	Skipped []string `json:"skipped,omitempty"` // kind:id
}

// live 是一件任務單或待辦現在的樣子（沒封存的都在；被刪除、封存的不在）。
type live struct {
	item      sdk.FocusItem
	recurring bool
}

// world 是挑選與回傳要的資料：候選（排好）與現在所有沒封存的任務單、待辦。
type world struct {
	cands []sdk.FocusItem
	live  map[string]live
}

// ensure：日期不是今天就整份重來，照候選挑最多 FocusMax 件（how: auto）。回傳有沒有改。
func (d *day) ensure(date string, w world) bool {
	if d.Date == date {
		return false
	}
	*d = day{Date: date, Items: []entry{}}
	for len(d.Items) < priority.FocusMax {
		if !d.pick(w) {
			break
		}
	}
	return true
}

// pick 把排序上下一件（不在名單上、今天沒換掉過的）加進名單（how: auto）；沒有可挑的回 false。
func (d *day) pick(w world) bool {
	for _, c := range w.cands {
		k := key(c.Kind, c.ID)
		if d.has(k) || slices.Contains(d.Skipped, k) {
			continue
		}
		d.Items = append(d.Items, entry{Kind: c.Kind, ID: c.ID, How: sdk.FocusHowAuto})
		return true
	}
	return false
}

// clone 是一份不共用 slice 的複本（記憶體裡的名單不會被呼叫端改到）。
func (d *day) clone() *day {
	c := *d
	c.Items = append([]entry(nil), d.Items...)
	c.Skipped = append([]string(nil), d.Skipped...)
	return &c
}

func (d *day) has(k string) bool { return d.index(k) >= 0 }

func (d *day) index(k string) int {
	return slices.IndexFunc(d.Items, func(e entry) bool { return e.key() == k })
}

// undone 數名單上還在、還沒做完的（被刪除或封存的不算）。
func (d *day) undone(w world) int {
	n := 0
	for _, e := range d.Items {
		if l, ok := w.live[e.key()]; ok && !l.item.Done {
			n++
		}
	}
	return n
}

// view 是回傳的名單：每件帶現在的資料、done、how；被刪除或封存的拿掉（不算做完）。
func (d *day) view(w world) []sdk.FocusItem {
	out := []sdk.FocusItem{}
	for _, e := range d.Items {
		l, ok := w.live[e.key()]
		if !ok {
			continue
		}
		it := l.item
		it.How = e.How
		out = append(out, it)
	}
	return out
}

// find 找出要放進來的那件：kind 空的照 id 找（先任務單、再待辦）。
func (w world) find(kind sdk.FocusKind, id string) (live, sdk.FocusKind, bool) {
	kinds := []sdk.FocusKind{kind}
	if kind == "" {
		kinds = []sdk.FocusKind{sdk.FocusKindTask, sdk.FocusKindReminder}
	}
	for _, k := range kinds {
		if l, ok := w.live[key(k, id)]; ok {
			return l, k, true
		}
	}
	return live{}, "", false
}

// checkRef 檢查 add、remove 收到的種類與編號（種類可以空：照編號找）。
func checkRef(kind sdk.FocusKind, id string) error {
	if kind != "" && kind != sdk.FocusKindTask && kind != sdk.FocusKindReminder {
		return platform.Invalid("kind", "種類只能是 task（任務單）或 reminder（待辦）")
	}
	if id == "" {
		return platform.Invalid("id", "要給任務單或待辦的編號")
	}
	return nil
}

// add 把一件放進名單（how: owner）。已經在名單上的不算錯、不重複放。
func (d *day) add(kind sdk.FocusKind, id, by string, w world) error {
	if err := checkRef(kind, id); err != nil {
		return err
	}
	l, kind, ok := w.find(kind, id)
	if !ok {
		return platform.NotFound("找不到這張任務單或這筆待辦（可能已經刪掉了）")
	}
	k := key(kind, id)
	if d.has(k) {
		return nil
	}
	switch {
	case l.recurring:
		return platform.Conflict("會重複的待辦在「每日」那一欄，不放進今天三件")
	case l.item.Done:
		return platform.Conflict("這件已經結束了（做完、取消或擱置），不用放進今天三件")
	case d.undone(w) >= priority.FocusMax:
		return platform.Conflict("今天三件已經滿了，先換掉一件")
	}
	d.Skipped = slices.DeleteFunc(d.Skipped, func(s string) bool { return s == k })
	d.Items = append(d.Items, entry{Kind: kind, ID: id, How: sdk.FocusHowOwner, By: by})
	return nil
}

// remove 把一件拿出名單、記成今天換掉的，沒做完的不到 FocusMax 件就補排序上的下一件（換一件）。
// 秘書不能拿掉主人自己放的（跟主人設的重要緊急一樣，TSK-31）。回傳補上的那件（沒有就 nil）。
func (d *day) remove(kind sdk.FocusKind, id, by string, w world) (*sdk.FocusItem, error) {
	if err := checkRef(kind, id); err != nil {
		return nil, err
	}
	i := slices.IndexFunc(d.Items, func(e entry) bool { return e.ID == id && (kind == "" || e.Kind == kind) })
	if i < 0 {
		return nil, platform.NotFound("這件不在今天三件裡")
	}
	e := d.Items[i]
	if platform.IsOwner(e.By) && !platform.IsOwner(by) {
		return nil, platform.Forbidden("這件是主人自己放進今天三件的，要拿掉先問主人")
	}
	d.Items = slices.Delete(d.Items, i, i+1)
	if !slices.Contains(d.Skipped, e.key()) {
		d.Skipped = append(d.Skipped, e.key())
	}
	if d.undone(w) >= priority.FocusMax || !d.pick(w) {
		return nil, nil
	}
	return d.last(w), nil
}

// more 照排序再挑一件（三件都做完時看板的「再挑一件」）；沒做完的已經 FocusMax 件回 CONFLICT，沒有可挑的回 nil。
func (d *day) more(w world) (*sdk.FocusItem, error) {
	if d.undone(w) >= priority.FocusMax {
		return nil, platform.Conflict("今天三件還沒做完，先做完或換掉一件")
	}
	if !d.pick(w) {
		return nil, nil
	}
	return d.last(w), nil
}

// last 是剛加進名單的那件（現在的資料）。
func (d *day) last(w world) *sdk.FocusItem {
	e := d.Items[len(d.Items)-1]
	l, ok := w.live[e.key()]
	if !ok {
		return nil
	}
	it := l.item
	it.How = e.How
	return &it
}
