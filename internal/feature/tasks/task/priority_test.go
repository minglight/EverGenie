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
	h.WithRecords(vault.Record{Kind: "goal", ID: "GOAL-3", Fields: map[string]any{"state": "active", "confirmed_by": "owner(web)", "period": "2026-10", "title": "這個月的目標", "text": "原話"}})
	a, err := m.Create(ctx, &sdk.TasksCreateRequest{Criteria: "條件", Title: "跟目標有關", Goal: "GOAL-3", By: &sdk.Actor{Name: "code"}})
	must(t, err)
	if a.ImportanceEffective != sdk.PriorityLevelHigh || !a.ImportanceAuto {
		t.Fatalf("掛在現在這一期目標、沒設重要的要算高：%+v", a)
	}
	if a.CriteriaOwner {
		t.Fatal("期間目標沒寫條件，掛上去不算主人的驗收條件")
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
