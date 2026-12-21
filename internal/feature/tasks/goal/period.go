package goal

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/base/vault"
	"github.com/minglight/evergenie/sdk"
)

// 期間目標（DEV-179，GOL-15～GOL-17）：Goal 多一個選填的 period，年 2027、季 2027-Q1、月 2027-01。
// 層級不存 parent：月在季裡、季在年裡，用日期算。「現在這一期」＝period 涵蓋現在（家的時區）而且 state 是 active。

var periodPattern = regexp.MustCompile(`^(\d{4})(?:-Q([1-4])|-(0[1-9]|1[0-2]))?$`)

// ParsePeriod 解析 period，回期間的種類與 [開始, 結束)（家的時區）。格式不對回 period 欄位錯誤。
func ParsePeriod(period string, loc *time.Location) (sdk.PeriodKind, time.Time, time.Time, error) {
	m := periodPattern.FindStringSubmatch(period)
	if m == nil {
		return "", time.Time{}, time.Time{}, platform.Invalid("period", "期間請寫 2027（年）、2027-Q1（季）或 2027-01（月）")
	}
	year, _ := strconv.Atoi(m[1])
	if year < 2000 || year > 2999 {
		return "", time.Time{}, time.Time{}, platform.Invalid("period", "期間的年份要在 2000 到 2999 之間")
	}
	if loc == nil {
		loc = time.Local
	}
	switch {
	case m[2] != "":
		q, _ := strconv.Atoi(m[2])
		start := time.Date(year, time.Month(3*(q-1)+1), 1, 0, 0, 0, 0, loc)
		return sdk.PeriodKindQuarter, start, start.AddDate(0, 3, 0), nil
	case m[3] != "":
		mon, _ := strconv.Atoi(m[3])
		start := time.Date(year, time.Month(mon), 1, 0, 0, 0, 0, loc)
		return sdk.PeriodKindMonth, start, start.AddDate(0, 1, 0), nil
	}
	start := time.Date(year, 1, 1, 0, 0, 0, 0, loc)
	return sdk.PeriodKindYear, start, start.AddDate(1, 0, 0), nil
}

// PeriodsOf 是 now（家的時區）所在的年、季、月三個 period 字串。
func PeriodsOf(now time.Time) (year, quarter, month string) {
	y := now.Year()
	return strconv.Itoa(y), fmt.Sprintf("%d-Q%d", y, (int(now.Month())-1)/3+1), fmt.Sprintf("%d-%02d", y, int(now.Month()))
}

// annotate 補上算出來的欄位（不存）：period_kind、period_current、period_over。
func annotate(g *sdk.Goal, now time.Time) {
	if g == nil {
		return
	}
	g.PeriodKind, g.PeriodCurrent, g.PeriodOver = "", false, false
	if g.Period == "" {
		return
	}
	kind, start, end, err := ParsePeriod(g.Period, now.Location())
	if err != nil {
		return
	}
	g.PeriodKind = kind
	active := g.State == sdk.GoalStateActive
	g.PeriodCurrent = active && !now.Before(start) && now.Before(end)
	g.PeriodOver = active && !now.Before(end)
}

// Current 讀現在這一期的期間目標（同一期可以有好幾個，先開的在前，DEV-183）。
// 給同塊的 task、reminder 算「掛在現在這一期」用：直接讀 vault、不拿 Goal 模組的鎖。now 要已經轉成家的時區。
func Current(ctx context.Context, fromVault interface {
	List(context.Context, string, vault.Query) ([]vault.Record, error)
}, now time.Time) ([]*sdk.Goal, error) {
	rs, err := fromVault.List(ctx, "goal", vault.Query{})
	if err != nil {
		return nil, err
	}
	var out []*sdk.Goal
	sort.SliceStable(rs, func(i, j int) bool { return idNumber(rs[i].ID) < idNumber(rs[j].ID) })
	for _, r := range rs {
		if field(r, "period") == "" || field(r, "state") != string(sdk.GoalStateActive) {
			continue
		}
		g, err := decode(r)
		if err != nil {
			continue // 壞掉的 Goal 不影響任務單與待辦的讀取
		}
		annotate(g, now)
		if g.PeriodCurrent {
			out = append(out, g)
		}
	}
	return out, nil
}

// CurrentTitles 是 Current 的 id → 標題。
func CurrentTitles(goals []*sdk.Goal) map[string]string {
	out := make(map[string]string, len(goals))
	for _, g := range goals {
		out[g.ID] = g.Title
	}
	return out
}

func idNumber(id string) int {
	i := strings.LastIndexByte(id, '-')
	n, _ := strconv.Atoi(id[i+1:])
	return n
}

// titleFrom 是期間目標沒給標題時的標題：原話的第一行，超過 40 字截掉加「…」。
func titleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) <= 40 {
		return line
	}
	return string([]rune(line)[:40]) + "…"
}

// OpenCounter 數掛在某些 Goal 底下、還沒結束的任務單與待辦（塊的組裝接上任務單與待辦模組；沒接就都是 0）。
type OpenCounter func(ctx context.Context, goalIDs []string) (tasks, reminders map[string]int, err error)

// SetOpenCounter 接上 OpenCounter（塊的 New 建好 task、reminder 之後呼叫，在 Start 之前）。
func (m *Module) SetOpenCounter(c OpenCounter) { m.counter = c }

// Periods 是 goals.periods：現在的年、季、月期間目標與底下沒結束的件數，加上期間過了還沒結的（舊的在前）。
func (m *Module) Periods(ctx context.Context) (*sdk.GoalsPeriodsResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	return m.periods(ctx)
}

func (m *Module) periods(ctx context.Context) (*sdk.GoalsPeriodsResponse, error) {
	now := m.d.Clock.Now().In(m.loc)
	current, err := Current(ctx, m.d.Vault, now)
	if err != nil {
		return nil, err
	}
	all, err := m.list(ctx, []sdk.GoalState{sdk.GoalStateActive})
	if err != nil {
		return nil, err
	}
	out := &sdk.GoalsPeriodsResponse{Current: &sdk.PeriodGoals{}}
	for _, g := range all {
		if g.PeriodOver {
			out.Overdue = append(out.Overdue, *g)
		}
	}
	sort.SliceStable(out.Overdue, func(i, j int) bool {
		_, a, _, _ := ParsePeriod(out.Overdue[i].Period, m.loc)
		_, b, _, _ := ParsePeriod(out.Overdue[j].Period, m.loc)
		return a.Before(b)
	})
	ids := make([]string, 0, len(current))
	for _, g := range current {
		ids = append(ids, g.ID)
	}
	tasks, reminders := map[string]int{}, map[string]int{}
	if m.counter != nil && len(ids) > 0 {
		if tasks, reminders, err = m.counter(ctx, ids); err != nil {
			return nil, err
		}
	}
	for _, g := range current {
		pg := sdk.PeriodGoal{Goal: g, OpenTasks: int32(tasks[g.ID]), OpenReminders: int32(reminders[g.ID])}
		switch g.PeriodKind {
		case sdk.PeriodKindYear:
			out.Current.Years = append(out.Current.Years, pg)
		case sdk.PeriodKindQuarter:
			out.Current.Quarters = append(out.Current.Quarters, pg)
		case sdk.PeriodKindMonth:
			out.Current.Months = append(out.Current.Months, pg)
		}
	}
	out.Current.Year, out.Current.Quarter, out.Current.Month = first(out.Current.Years), first(out.Current.Quarters), first(out.Current.Months)
	return out, nil
}

func first(goals []sdk.PeriodGoal) *sdk.PeriodGoal {
	if len(goals) == 0 {
		return nil
	}
	return &goals[0]
}

// checkPeriod 檢查新的期間目標：格式對、同一期沒有一字不差的（連按兩次、排程重跑時才不會記兩份，回 CONFLICT）。
// 同一期不限個數：工作、生活這種不同方向分開訂（主人 2026-12-22）。
func (m *Module) checkPeriod(ctx context.Context, period, text string) error {
	if _, _, _, err := ParsePeriod(period, m.loc); err != nil {
		return err
	}
	all, err := m.list(ctx, []sdk.GoalState{sdk.GoalStateDraft, sdk.GoalStateActive})
	if err != nil {
		return err
	}
	for _, g := range all {
		if g.Period == period && strings.TrimSpace(g.Text) == strings.TrimSpace(text) {
			return platform.Conflict(period + " 這一期已經有一樣的目標 " + g.ID + "「" + g.Title + "」，不用再記一次")
		}
	}
	return nil
}
