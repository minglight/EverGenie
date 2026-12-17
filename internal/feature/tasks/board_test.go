package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/bus"
	"github.com/minglight/evergenie/internal/base/timer"
	"github.com/minglight/evergenie/internal/base/vault/homefixture"
	"github.com/minglight/evergenie/internal/feature/tasks/goal"
	"github.com/minglight/evergenie/sdk"
)

// 首頁的 focus（今天三件）與 period_goals（現在這一期的期間目標）：塊把任務單、待辦、Goal 接起來（DEV-179）。
func TestBoardFocusAndPeriodGoals(t *testing.T) {
	h := homefixture.New(t)
	ctx := context.Background()
	messages := bus.New(bus.Deps{Vault: h.Vault, Clock: h.Clock})
	messages.SetHome(h.Dir)
	timing := timer.NewScheduler(h.Clock)
	timing.SetHome(h.Dir)
	blk := New(Deps{Vault: h.Vault, Bus: messages, Timer: timing, Agents: fakeAgents{}, Notify: fakeNotify{}, Clock: h.Clock})
	blk.SetSessions(fakeSessions{})
	blk.SetHome(h.Dir)
	all := app.New(messages, timing, blk)
	if err := all.Assemble(); err != nil {
		t.Fatal(err)
	}
	if err := all.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = all.Stop(ctx) })

	g, err := blk.GoalStore().Create(ctx, goal.CreateSpec{Text: "這個月把文件整理完", Criteria: "文件都歸檔", Period: "2026-10", By: "owner(test)"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blk.TaskStore().Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "整理文件", Goal: g.ID, By: &sdk.Actor{Name: "code"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := blk.ReminderStore().Create(ctx, &sdk.RemindersCreateRequest{Content: "繳費", Owner: "code", At: h.Clock.Now().Add(time.Hour), Importance: "high", By: &sdk.Actor{Name: "owner(test)"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := blk.ReminderStore().Create(ctx, &sdk.RemindersCreateRequest{Content: "看看就好", Owner: "code", At: h.Clock.Now().Add(2 * time.Hour), By: &sdk.Actor{Name: "owner(test)"}}); err != nil {
		t.Fatal(err)
	}

	parts := map[string]app.BoardPart{}
	ps, err := all.Board()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		parts[p.Key] = p
	}
	focus, err := parts["focus"].Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	items := focus.([]sdk.FocusItem)
	if len(items) != 2 || items[0].Title != "繳費" || items[0].PriorityTier != sdk.PriorityTierFirst || items[1].ID == "" || items[1].GoalTitle != "這個月把文件整理完" || items[0].Done || items[0].How != sdk.FocusHowAuto {
		t.Fatalf("今天三件：重要又急的在前，掛在這一期目標的單自動算重要也進；只急不重要的待辦不進：%+v", items)
	}
	// 經過真的任務單與待辦：做完那筆待辦，名單照舊、標做完（不自動補）。
	if _, err := blk.ReminderStore().Done(ctx, items[0].ID, "owner(test)"); err != nil {
		t.Fatal(err)
	}
	again, err := parts["focus"].Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.([]sdk.FocusItem); len(got) != 2 || !got[0].Done || got[0].ID != items[0].ID || got[1].Done {
		t.Fatalf("做完的留在名單上：%+v", got)
	}
	pg, err := parts["period_goals"].Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cur := pg.(*sdk.PeriodGoals)
	if cur.Month == nil || cur.Month.Goal.ID != g.ID || cur.Month.OpenTasks != 1 || cur.Month.OpenReminders != 0 || cur.Year != nil {
		t.Fatalf("現在這一期：月目標底下一張沒結束的單：%+v", cur)
	}
}
