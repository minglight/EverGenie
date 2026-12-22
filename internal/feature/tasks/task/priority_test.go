package task

import (
	"context"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/base/vault"
	"github.com/minglight/evergenie/sdk"
)

func lv(s string) *sdk.PriorityLevel { v := sdk.PriorityLevel(s); return &v }

func TestDueParsingAndClearing(t *testing.T) {
	m, h, _ := fixture(t)
	ctx := context.Background()
	loc := h.Clock.Now().Location()
	a, err := m.Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "繳稅", DueAt: "2026-10-25", By: &sdk.Actor{Name: "code"}})
	must(t, err)
	if want := time.Date(2026, 10, 25, 23, 59, 0, 0, loc); !a.DueAt.Equal(want) {
		t.Fatalf("只有日期要算當天 23:59（家的時區），得到 %v", a.DueAt)
	}
	b, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{DueAt: ptr("2026-10-24 09:30")}, "code")
	must(t, err)
	if want := time.Date(2026, 10, 24, 9, 30, 0, 0, loc); !b.DueAt.Equal(want) {
		t.Fatalf("日期加時間，得到 %v", b.DueAt)
	}
	if b.UrgencyEffective != sdk.PriorityLevelHigh || !b.UrgencyAuto {
		t.Fatalf("到期在 24 小時內緊急要自動算高：%+v", b)
	}
	c, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{DueAt: ptr("")}, "owner(web)")
	must(t, err)
	if !c.DueAt.IsZero() || c.UrgencyAuto {
		t.Fatalf("空字串要清掉到期時間：%+v", c)
	}
	if _, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{DueAt: ptr("下週")}, "code"); platform.CodeOf(err) != sdk.ErrorCodeInvalid {
		t.Fatalf("看不懂的到期時間要回欄位錯誤，得到 %v", err)
	}
}

func TestOwnerSetPriorityBlocksSecretary(t *testing.T) {
	m, _, _ := fixture(t)
	ctx := context.Background()
	a := makeTask(t, m, sdk.TaskTypeTask)
	if a.ImportanceEffective != sdk.PriorityLevelNormal || a.PriorityOwner {
		t.Fatalf("沒設的單重要算中：%+v", a)
	}
	b, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{Importance: lv("high")}, "owner(web)")
	must(t, err)
	if !b.PriorityOwner || b.Importance != "high" || b.PriorityTier != sdk.PriorityTierImportant {
		t.Fatalf("主人設重要高：%+v", b)
	}
	if _, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{Importance: lv("low")}, "code"); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("秘書改主人設的重要要被擋，得到 %v", err)
	}
	if _, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{Importance: lv("high")}, "code"); err != nil {
		t.Fatalf("秘書寫同值要放行：%v", err)
	}
	if _, err := m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{DueAt: ptr("2026-11-01")}, "code"); err != nil {
		t.Fatalf("到期時間不受主人設的限制：%v", err)
	}
	if _, err := m.Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "x", Importance: "urgent", By: &sdk.Actor{Name: "code"}}); platform.CodeOf(err) != sdk.ErrorCodeInvalid {
		t.Fatalf("不合法的重要要回欄位錯誤，得到 %v", err)
	}
	s, err := m.Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "秘書判斷", Importance: "high", By: &sdk.Actor{Name: "code"}})
	must(t, err)
	if s.PriorityOwner {
		t.Fatal("秘書設的不算主人設的")
	}
}

func TestTaskOnCurrentPeriodGoalCountsImportant(t *testing.T) {
	m, h, _ := fixture(t)
	ctx := context.Background()
	h.WithRecords(vault.Record{Kind: "goal", ID: "GOAL-3", Fields: map[string]any{"state": "active", "confirmed_by": "owner(web)", "period": "2026-10", "title": "這個月的目標", "text": "原話", "criteria": "主人說的條件"}})
	a, err := m.Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "跟目標有關", Goal: "GOAL-3", By: &sdk.Actor{Name: "code"}})
	must(t, err)
	if a.ImportanceEffective != sdk.PriorityLevelHigh || !a.ImportanceAuto {
		t.Fatalf("掛在現在這一期目標、沒設重要的要算高：%+v", a)
	}
	// 下個月：目標不是現在這一期，就不自動算高
	h.Clock.Set(time.Date(2026, 11, 2, 9, 0, 0, 0, h.Clock.Now().Location()))
	got, err := m.Get(ctx, a.ID)
	must(t, err)
	if got.ImportanceEffective != sdk.PriorityLevelNormal || got.ImportanceAuto {
		t.Fatalf("期間過了不再自動算高：%+v", got)
	}
}

func TestListReturnsComputedFieldsWithoutReordering(t *testing.T) {
	m, h, _ := fixture(t)
	ctx := context.Background()
	a := makeTask(t, m, sdk.TaskTypeTask)
	_, err := m.Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "急", Urgency: "high", Importance: "high", By: &sdk.Actor{Name: "owner(web)"}})
	must(t, err)
	_, err = m.Update(ctx, a.ID, &sdk.TasksUpdateRequest{Importance: lv("high")}, "code")
	must(t, err)
	h.Clock.Advance(10 * 24 * time.Hour)
	list, err := m.List(ctx, &sdk.TasksListRequest{})
	must(t, err)
	if len(list) != 2 || list[0].ID != a.ID {
		t.Fatalf("清單順序不因重要緊急改變：%v", list)
	}
	if list[1].PriorityTier != sdk.PriorityTierFirst || list[1].PriorityRank != 0 {
		t.Fatalf("清單要帶算出來的欄位：%+v", list[1])
	}
	if list[0].StaleDays != 10 {
		t.Fatalf("重要高、沒到期、10 天沒動：stale_days 要是 10，得到 %d", list[0].StaleDays)
	}
}

// 期間目標是方向、不是授權（DEV-179，GOL-15）：掛在底下的單，秘書不能因此自己結，照舊送主人驗收；
// 主人在看板開的、秘書照主人的話代記的（owner(chat)）都一樣。
func TestTaskOnPeriodGoalCannotSelfClose(t *testing.T) {
	m, h, _ := fixture(t)
	ctx := context.Background()
	h.WithRecords(
		vault.Record{Kind: "goal", ID: "GOAL-3", Fields: map[string]any{"state": "active", "confirmed_by": "owner(web)", "period": "2026-10", "title": "這個月", "text": "原話", "criteria": "主人說的條件"}},
		vault.Record{Kind: "goal", ID: "GOAL-4", Fields: map[string]any{"state": "active", "confirmed_by": "owner(chat)", "period": "2026-Q4", "title": "這一季", "text": "原話", "criteria": "主人說的條件"}},
	)
	ok := &sdk.TasksCloseRequest{Status: sdk.TaskStatusDone, Result: "好了", Verify: sdk.VerifyVerified, VerifyHow: "照條件看過"}
	for _, g := range []string{"GOAL-3", "GOAL-4"} {
		a, err := m.Create(ctx, &sdk.TasksCreateRequest{Title: "掛在期間目標", Criteria: "秘書寫的", Goal: g, By: &sdk.Actor{Name: "code"}})
		must(t, err)
		if _, err = m.Close(ctx, a.ID, ok, "code"); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
			t.Fatalf("%s：掛在期間目標底下不能自己結，得到 %v", g, err)
		}
	}
}

// Goal 標的負責秘書只是標示（DEV-189）：掛在底下的單可以派給任何一位，不限標了的那幾位。
func TestTaskOnGoalCanGoToAnyAgent(t *testing.T) {
	m, h, _ := fixture(t)
	h.WithRecords(vault.Record{Kind: "goal", ID: "GOAL-3", Fields: map[string]any{"state": "active", "confirmed_by": "owner(web)", "period": "2026-10", "agent": "work", "agents": []string{"work", "life"}, "title": "這個月", "text": "原話", "criteria": "條件"}})
	a, err := m.Create(context.Background(), &sdk.TasksCreateRequest{Title: "別人做", Agent: "code", Criteria: "好了", Goal: "GOAL-3", By: &sdk.Actor{Name: "owner(web)"}})
	must(t, err)
	if a.Agent != "code" || a.Goal != "GOAL-3" {
		t.Fatalf("沒標在 Goal 上的秘書也能接單：%+v", a)
	}
}
