package reminder

import (
	"context"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/base/vault"
	"github.com/minglight/evergenie/sdk"
)

func lv(s string) *sdk.PriorityLevel { v := sdk.PriorityLevel(s); return &v }

func TestReminderPriorityOwnerAndComputed(t *testing.T) {
	m, h, _ := fixture(t)
	ctx := context.Background()
	soon := h.Clock.Now().Add(2 * time.Hour)
	r := create(t, m, &sdk.RemindersCreateRequest{Owner: "life", At: soon, Importance: "high"})
	if !r.PriorityOwner || r.PriorityTier != sdk.PriorityTierFirst || !r.UrgencyAuto {
		t.Fatalf("主人記的重要高、兩小時內到期：要是先做、緊急自動算高：%+v", r)
	}
	if _, err := m.Update(ctx, r.ID, &sdk.RemindersUpdateRequest{Urgency: lv("low")}, "life"); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("秘書改主人設的緊急要被擋，得到 %v", err)
	}
	got, err := m.Update(ctx, r.ID, &sdk.RemindersUpdateRequest{Importance: lv("")}, "owner(web)")
	must(t, err)
	if got.PriorityOwner || got.Importance != "" {
		t.Fatalf("主人清掉後不再算主人設的：%+v", got)
	}
}

func TestReminderUrgencyUsesOriginalDue(t *testing.T) {
	m, h, _ := fixture(t)
	ctx := context.Background()
	now := h.Clock.Now()
	r := create(t, m, &sdk.RemindersCreateRequest{Owner: "life", At: now.Add(time.Hour)})
	// 延後到十天後：原本該做的時間（due_at）還是一小時後，緊急照它算。
	s, err := m.Snooze(ctx, r.ID, now.Add(10*24*time.Hour).Format(time.RFC3339), "life")
	must(t, err)
	if s.DueAt.IsZero() || s.UrgencyEffective != sdk.PriorityLevelHigh {
		t.Fatalf("延後過的待辦照原本該做的時間算緊急：%+v", s)
	}
}

func TestReminderCreateWithGoal(t *testing.T) {
	m, h, _ := fixture(t)
	h.WithRecords(vault.Record{Kind: "goal", ID: "GOAL-3", Fields: map[string]any{"state": "active", "confirmed_by": "owner(web)", "period": "2026-10", "title": "這個月", "text": "原話"}})
	r := create(t, m, &sdk.RemindersCreateRequest{Owner: "life", Goal: "GOAL-3", By: &sdk.Actor{Name: "life"}})
	if r.Goal != "GOAL-3" || r.ImportanceEffective != sdk.PriorityLevelHigh || !r.ImportanceAuto || r.PriorityOwner {
		t.Fatalf("記待辦可以掛期間目標，沒設重要算高：%+v", r)
	}
	if _, err := m.Create(context.Background(), &sdk.RemindersCreateRequest{Content: "x", Owner: "life", Goal: "GOAL-404", By: &sdk.Actor{Name: "life"}}); err == nil {
		t.Fatal("掛不存在的 Goal 要回錯")
	}
}
