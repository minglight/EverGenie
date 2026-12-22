package goal

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

func TestParsePeriodFormats(t *testing.T) {
	loc := time.FixedZone("Asia/Taipei", 8*3600)
	cases := []struct {
		in         string
		kind       sdk.PeriodKind
		start, end time.Time
	}{
		{"2027", sdk.PeriodKindYear, time.Date(2027, 1, 1, 0, 0, 0, 0, loc), time.Date(2028, 1, 1, 0, 0, 0, 0, loc)},
		{"2027-Q4", sdk.PeriodKindQuarter, time.Date(2027, 10, 1, 0, 0, 0, 0, loc), time.Date(2028, 1, 1, 0, 0, 0, 0, loc)},
		{"2027-02", sdk.PeriodKindMonth, time.Date(2027, 2, 1, 0, 0, 0, 0, loc), time.Date(2027, 3, 1, 0, 0, 0, 0, loc)},
	}
	for _, c := range cases {
		kind, start, end, err := ParsePeriod(c.in, loc)
		if err != nil || kind != c.kind || !start.Equal(c.start) || !end.Equal(c.end) {
			t.Fatalf("%s：得到 %s %v %v %v", c.in, kind, start, end, err)
		}
	}
	for _, bad := range []string{"", "27", "2027-Q5", "2027-13", "2027-1", "2027Q1", "2027-00", "1999"} {
		if _, _, _, err := ParsePeriod(bad, loc); platform.CodeOf(err) != sdk.ErrorCodeInvalid {
			t.Fatalf("%q 要回欄位錯誤，得到 %v", bad, err)
		}
	}
}

func TestPeriodsOfHandlesBoundaries(t *testing.T) {
	loc := time.FixedZone("Asia/Taipei", 8*3600)
	cases := []struct {
		now     time.Time
		y, q, m string
	}{
		{time.Date(2027, 1, 1, 0, 0, 0, 0, loc), "2027", "2027-Q1", "2027-01"},
		{time.Date(2027, 3, 31, 23, 59, 0, 0, loc), "2027", "2027-Q1", "2027-03"},
		{time.Date(2027, 4, 1, 0, 0, 0, 0, loc), "2027", "2027-Q2", "2027-04"},
		{time.Date(2027, 12, 31, 23, 59, 0, 0, loc), "2027", "2027-Q4", "2027-12"},
	}
	for _, c := range cases {
		y, q, m := PeriodsOf(c.now)
		if y != c.y || q != c.q || m != c.m {
			t.Fatalf("%v：得到 %s %s %s", c.now, y, q, m)
		}
	}
}

func TestAnnotateCurrentAndOverAtBoundaries(t *testing.T) {
	loc := time.FixedZone("Asia/Taipei", 8*3600)
	// 家的時區：台北 2027-01-01 00:30 已經是 2027 年，UTC 還是 2026 年。
	newYear := time.Date(2027, 1, 1, 0, 30, 0, 0, loc)
	for _, c := range []struct {
		period        string
		now           time.Time
		current, over bool
	}{
		{"2027", newYear, true, false},
		{"2026", newYear, false, true},
		{"2026-Q4", newYear, false, true},
		{"2027-Q1", newYear, true, false},
		{"2027-Q1", time.Date(2027, 4, 1, 0, 0, 0, 0, loc), false, true},
		{"2027-01", time.Date(2027, 1, 31, 23, 59, 0, 0, loc), true, false},
		{"2027-02", newYear, false, false}, // 還沒到
	} {
		g := &sdk.Goal{Period: c.period, State: sdk.GoalStateActive}
		annotate(g, c.now)
		if g.PeriodCurrent != c.current || g.PeriodOver != c.over {
			t.Fatalf("%s 在 %v：current=%v over=%v", c.period, c.now, g.PeriodCurrent, g.PeriodOver)
		}
	}
	done := &sdk.Goal{Period: "2027", State: sdk.GoalStateDone}
	annotate(done, newYear)
	if done.PeriodCurrent || done.PeriodOver || done.PeriodKind != sdk.PeriodKindYear {
		t.Fatalf("結了的期間目標不算現在這一期：%+v", done)
	}
}

func TestCreatePeriodGoalNeedsCriteria(t *testing.T) {
	m, h, n, _ := fixture(t)
	// 法律第 4 條：期間目標也一定要有驗收條件（主人 2026-12-17 定）。
	if _, err := m.Create(ctx, CreateSpec{Text: "這個月把房間整理好", Period: "2026-10", By: "owner(test)"}); platform.CodeOf(err) != sdk.ErrorCodeInvalid || !strings.Contains(err.Error(), "怎樣算達成") {
		t.Fatalf("期間目標沒條件要回欄位錯誤，得到 %v", err)
	}
	g, err := m.Create(ctx, CreateSpec{Text: "這個月把房間整理好\n細節之後再說", Criteria: "地板上沒有東西", Period: "2026-10", By: "owner(test)"})
	if err != nil {
		t.Fatal(err)
	}
	if g.State != sdk.GoalStateActive || g.Title != "這個月把房間整理好" || g.Criteria != "地板上沒有東西" || g.Period != "2026-10" {
		t.Fatalf("主人開的期間目標：直接生效、標題用原話第一行：%+v", g)
	}
	if !g.PeriodCurrent || g.PeriodKind != sdk.PeriodKindMonth {
		t.Fatalf("2026-10 在測試時鐘（2026-10-23）是現在這一期：%+v", g)
	}
	rec, err := h.Vault.Get(ctx, "goal", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"period_kind", "period_current", "period_over"} {
		if _, ok := rec.Fields[k]; ok {
			t.Fatalf("算出來的欄位 %s 不能存：%v", k, rec.Fields)
		}
	}
	if rec.Fields["period"] != "2026-10" {
		t.Fatalf("period 要存：%v", rec.Fields)
	}
	// 同一期可以有好幾個（工作、生活分開訂）；一字不差的才擋。
	if _, err := m.Create(ctx, CreateSpec{Text: "另一個方向", Criteria: "條件", Period: "2026-10", By: "owner(test)"}); err != nil {
		t.Fatalf("同一期不同方向要能再開：%v", err)
	}
	if _, err := m.Create(ctx, CreateSpec{Text: " " + g.Text + " ", Criteria: "條件", Period: "2026-10", By: "owner(test)"}); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("一字不差的要回衝突，得到 %v", err)
	}
	// 一般 Goal 還是要條件
	if _, err := m.Create(ctx, CreateSpec{Title: "一般", Text: "一般", By: "owner(test)"}); platform.CodeOf(err) != sdk.ErrorCodeInvalid {
		t.Fatalf("一般 Goal 沒條件要回欄位錯誤，得到 %v", err)
	}
	// 撤回後可以再開
	if _, err := m.Withdraw(ctx, g.ID, "owner(test)"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, CreateSpec{Text: "換一個", Criteria: "條件", Period: "2026-10", By: "owner(test)"}); err != nil {
		t.Fatalf("舊的撤回後要能再開：%v", err)
	}
	if len(n.sent) != 0 {
		t.Fatalf("期間目標不寄確認通知，寄了 %d 則", len(n.sent))
	}
}

func TestSecretaryRecordsPeriodGoalOnlyFromOwner(t *testing.T) {
	m, _, n, _ := fixture(t)
	if _, err := m.Create(ctx, CreateSpec{Text: "今年存到一筆錢", Criteria: "存到十萬", Period: "2026", By: "life"}); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("秘書沒標主人說的要被擋，得到 %v", err)
	}
	if _, err := m.Create(ctx, CreateSpec{Title: "一般", Text: "一般", Criteria: "條件", FromOwner: true, By: "life"}); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("一般 Goal 秘書還是不能直接開，得到 %v", err)
	}
	if _, err := m.Create(ctx, CreateSpec{Text: "今年存到一筆錢", Period: "2026", FromOwner: true, By: "life"}); platform.CodeOf(err) != sdk.ErrorCodeInvalid || !strings.Contains(err.Error(), "怎樣算達成") {
		t.Fatalf("秘書替主人記期間目標沒帶主人說的驗收條件要擋下、叫她去問主人，得到 %v", err)
	}
	g, err := m.Create(ctx, CreateSpec{Text: "今年存到一筆錢", Criteria: "存到十萬", Period: "2026", FromOwner: true, By: "life"})
	if err != nil {
		t.Fatal(err)
	}
	if g.State != sdk.GoalStateActive || g.ConfirmedBy != "owner(chat)" || g.Agent != "life" || g.Criteria != "存到十萬" {
		t.Fatalf("秘書照抄主人的期間目標直接生效：%+v", g)
	}
	if len(n.sent) != 0 {
		t.Fatalf("不寄確認通知，寄了 %d 則", len(n.sent))
	}
}

// DEV-189：期間目標可以標好幾位負責秘書，同一個月工作、生活、運動各一個；只是標示，開、改、結都不傳話。
func TestPeriodGoalAgentsAreOnlyALabel(t *testing.T) {
	m, _, _, _ := fixture(t)
	mail := &fakeMail{}
	m.d.Mail = mail
	for _, c := range []struct {
		text   string
		agents []string
	}{{"工作", []string{"work", "code"}}, {"生活", []string{"life"}}, {"運動", nil}} {
		g, err := m.Create(ctx, CreateSpec{Text: c.text, Criteria: "做到了", Agents: c.agents, Period: "2026-10", By: "owner(web)"})
		if err != nil {
			t.Fatal(err)
		}
		want := c.agents
		if want == nil {
			want = []string{"owner(web)"}
		}
		if got := agentsOf(g); !slices.Equal(got, want) {
			t.Fatalf("%s：負責的秘書是 %v，要 %v", c.text, got, want)
		}
	}
	r, err := m.Periods(ctx)
	if err != nil || len(r.Current.Months) != 3 {
		t.Fatalf("三個月目標都要列：%+v %v", r, err)
	}
	id := r.Current.Months[2].Goal.ID
	g, err := m.Update(ctx, UpdateSpec{ID: id, Agents: &[]string{"life", "code"}, By: "owner(web)"})
	if err != nil || !slices.Equal(agentsOf(g), []string{"life", "code"}) || len(g.Edits) != 1 {
		t.Fatalf("期間目標之後也能補標秘書：%+v %v", g, err)
	}
	if _, err := m.Done(ctx, id, "", "owner(web)"); err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 0 {
		t.Fatalf("標示不傳話，傳了 %d 則", len(mail.sent))
	}
}

func TestPeriodsListsCurrentAndOverdue(t *testing.T) {
	m, h, _, _ := fixture(t)
	for _, p := range []string{"2026", "2026-Q4", "2026-10", "2026-09"} {
		if _, err := m.Create(ctx, CreateSpec{Text: "目標 " + p, Criteria: "做到了", Period: p, By: "owner(test)"}); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	m.SetOpenCounter(func(_ context.Context, ids []string) (map[string]int, map[string]int, error) {
		asked = ids
		return map[string]int{"GOAL-3": 2}, map[string]int{"GOAL-3": 1}, nil
	})
	r, err := m.Periods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Current.Year == nil || r.Current.Quarter == nil || r.Current.Month == nil || r.Current.Month.Goal.Period != "2026-10" {
		t.Fatalf("現在這一期的年、季、月都要有：%+v", r.Current)
	}
	if r.Current.Month.OpenTasks != 2 || r.Current.Month.OpenReminders != 1 || len(asked) != 3 {
		t.Fatalf("月目標底下的件數：%+v，問了 %v", r.Current.Month, asked)
	}
	if len(r.Overdue) != 1 || r.Overdue[0].Period != "2026-09" || !r.Overdue[0].PeriodOver {
		t.Fatalf("期間過了還沒結的要列出來：%+v", r.Overdue)
	}
	// 同一個月再訂一個方向：兩個都列、先開的在前；舊欄位給第一個。
	if _, err := m.Create(ctx, CreateSpec{Text: "生活的目標", Criteria: "做到了", Period: "2026-10", By: "owner(test)"}); err != nil {
		t.Fatal(err)
	}
	if r, err = m.Periods(ctx); err != nil || len(r.Current.Months) != 2 || r.Current.Months[0].Goal.ID != "GOAL-3" || r.Current.Months[1].Goal.Text != "生活的目標" || r.Current.Month.Goal.ID != "GOAL-3" || len(asked) != 4 {
		t.Fatalf("同一個月兩個目標：%+v %v，問了 %v", r.Current, err, asked)
	}
	// 過了月底：10 月的變成 overdue，月目標空了
	h.Clock.Set(time.Date(2026, 11, 1, 9, 0, 0, 0, h.Clock.Now().Location()))
	r, err = m.Periods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Current.Month != nil || r.Current.Quarter == nil || len(r.Overdue) != 3 {
		t.Fatalf("11 月 1 日：月目標要空、季還在、三個 overdue：%+v %+v", r.Current, r.Overdue)
	}
}
