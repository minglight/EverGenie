package goal

import (
	"reflect"
	"strings"
	"testing"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

func ptr(s string) *string { return &s }

func editFixture(t *testing.T) (*Module, *fakeMail, *fakeNotify, Goal) {
	t.Helper()
	m, _, n, _ := fixture(t)
	mail := &fakeMail{}
	m.d.Agents = fakeRoster{"code": "code", "work": "work"}
	m.d.Mail = mail
	g, err := m.Create(ctx, CreateSpec{Title: "整理報表", Text: "把三月的報表整理好", Criteria: "每一天都有一列", Agent: "code", By: "owner(web)"})
	if err != nil {
		t.Fatal(err)
	}
	mail.sent = nil // 「指定你負責」那則不算
	return m, mail, n, g
}

// 主人改內容：存新的、紀錄留下改之前的值、告訴負責的秘書；沒改到東西就不寫、不傳。
func TestOwnerEditsGoalAndKeepsOldContent(t *testing.T) {
	m, mail, _, g := editFixture(t)
	out, err := m.Update(ctx, UpdateSpec{ID: g.ID, Text: ptr("把整季的報表整理好"), Criteria: ptr("每一週都有一列"), By: "owner(web)"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "把整季的報表整理好" || out.Criteria != "每一週都有一列" || out.Title != "整理報表" || out.Agent != "code" {
		t.Fatalf("改完的內容：%+v", out)
	}
	stored, err := m.Get(ctx, g.ID)
	if err != nil || len(stored.Edits) != 1 {
		t.Fatalf("修改紀錄：%+v %v", stored, err)
	}
	e := stored.Edits[0]
	if !reflect.DeepEqual(e.Changed, []string{"text", "criteria"}) || e.Text != "把三月的報表整理好" || e.Criteria != "每一天都有一列" || e.By != "owner(web)" || e.At.IsZero() {
		t.Fatalf("紀錄要留改之前的值：%+v", e)
	}
	if len(mail.sent) != 1 || mail.sent[0].To != "code" || !strings.Contains(mail.sent[0].Body, "把整季的報表整理好") || !strings.Contains(mail.sent[0].Body, "每一週都有一列") {
		t.Fatalf("要告訴負責的秘書新的內容：%+v", mail.sent)
	}
	same, err := m.Update(ctx, UpdateSpec{ID: g.ID, Title: ptr(" 整理報表 "), Text: ptr("把整季的報表整理好"), By: "owner(web)"})
	if err != nil || len(same.Edits) != 1 || len(mail.sent) != 1 {
		t.Fatalf("沒改到東西不該留紀錄：%+v %v", same, err)
	}
}

// 秘書改不了內容、不能重新打開；檔案不動。
func TestSecretaryCannotEditOrReopenGoal(t *testing.T) {
	m, mail, _, g := editFixture(t)
	for _, by := range []string{"code", "work", "system"} {
		if _, err := m.Update(ctx, UpdateSpec{ID: g.ID, Criteria: ptr("改寬"), By: by}); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
			t.Fatalf("%s 改了 Goal：%v", by, err)
		}
	}
	if _, err := m.Done(ctx, g.ID, "做完了", "code"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Reopen(ctx, g.ID, "code"); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("秘書重新打開了 Goal：%v", err)
	}
	got, err := m.Get(ctx, g.ID)
	if err != nil || got.Criteria != "每一天都有一列" || got.State != sdk.GoalStateDone || len(got.Edits) != 0 || len(mail.sent) != 0 {
		t.Fatalf("被擋的寫入不能留下東西：%+v %v", got, err)
	}
}

// 必填的不能改成空白；沒有這位秘書擋下；草稿、已結束的不能直接改。
func TestOwnerEditValidation(t *testing.T) {
	m, _, _, g := editFixture(t)
	for field, s := range map[string]UpdateSpec{
		"title": {Title: ptr(" ")}, "text": {Text: ptr("")}, "criteria": {Criteria: ptr("\n")}, "agent": {Agents: &[]string{"nobody"}},
	} {
		s.ID, s.By = g.ID, "owner(web)"
		_, err := m.Update(ctx, s)
		if e := platform.SDKError(err); err == nil || e.Code != sdk.ErrorCodeInvalid || e.Field != field {
			t.Errorf("%s：%v", field, err)
		}
	}
	draft := propose(t, m)
	if _, err := m.Update(ctx, UpdateSpec{ID: draft.ID, Title: ptr("x"), By: "owner(web)"}); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("草稿：%v", err)
	}
	if _, err := m.Withdraw(ctx, g.ID, "owner(web)"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(ctx, UpdateSpec{ID: g.ID, Title: ptr("x"), By: "owner(web)"}); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("已結束：%v", err)
	}
}

// 換負責的秘書：舊的知道不用做了、新的拿到內容；拿掉負責的只告訴舊的。
func TestOwnerChangesGoalAgentTellsBoth(t *testing.T) {
	m, mail, _, g := editFixture(t)
	out, err := m.Update(ctx, UpdateSpec{ID: g.ID, Agents: &[]string{"work"}, By: "owner(web)"})
	if err != nil || out.Agent != "work" || out.Agents != nil || !reflect.DeepEqual(out.Edits[0].Agents, []string{"code"}) {
		t.Fatalf("%+v %v", out, err)
	}
	if len(mail.sent) != 2 || mail.sent[0].To != "code" || mail.sent[1].To != "work" || !strings.Contains(mail.sent[1].Body, "把三月的報表整理好") {
		t.Fatalf("傳話：%+v", mail.sent)
	}
	out, err = m.Update(ctx, UpdateSpec{ID: g.ID, Agents: &[]string{}, By: "owner(web)"})
	if err != nil || out.Agent != "owner(web)" || len(mail.sent) != 3 || mail.sent[2].To != "work" {
		t.Fatalf("%+v %v %+v", out, err, mail.sent)
	}
	out, err = m.Update(ctx, UpdateSpec{ID: g.ID, Agents: &[]string{}, By: "owner(cli)"})
	if err != nil || len(out.Edits) != 2 {
		t.Fatalf("本來就沒指定不算改：%+v %v", out, err)
	}
}

// 好幾位一起負責（主人 2026-12-22）：每一位都收到指定、知道跟誰一起、誰回報；改人時只有新加的收到指定；標完成每一位都知道。
func TestGoalWithSeveralAgents(t *testing.T) {
	m, mail, _, _ := editFixture(t)
	m.d.Agents = fakeRoster{"code": "code", "work": "work", "life": "life"}
	g, err := m.Create(ctx, CreateSpec{Title: "搬家", Text: "搬到新家", Criteria: "舊家清空", Agents: []string{"work", "code", "work", " "}, By: "owner(web)"})
	if err != nil || g.Agent != "work" || !reflect.DeepEqual(g.Agents, []string{"work", "code"}) {
		t.Fatalf("%+v %v", g, err)
	}
	if len(mail.sent) != 2 || mail.sent[0].To != "work" || mail.sent[1].To != "code" || mail.sent[0].IdempotencyKey == mail.sent[1].IdempotencyKey {
		t.Fatalf("每一位各收一則：%+v", mail.sent)
	}
	if !strings.Contains(mail.sent[0].Body, "由你用 goal done 回報") || !strings.Contains(mail.sent[1].Body, "告訴 work") {
		t.Fatalf("要說誰回報：%s\n%s", mail.sent[0].Body, mail.sent[1].Body)
	}
	mail.sent = nil
	g, err = m.Update(ctx, UpdateSpec{ID: g.ID, Agents: &[]string{"work", "life"}, By: "owner(web)"})
	if err != nil || !reflect.DeepEqual(g.Agents, []string{"work", "life"}) || !reflect.DeepEqual(g.Edits[0].Agents, []string{"work", "code"}) {
		t.Fatalf("%+v %v", g, err)
	}
	got := map[string]string{}
	for _, e := range mail.sent {
		got[e.To] = e.IdempotencyKey
	}
	if len(mail.sent) != 3 || !strings.Contains(got["life"], "#assigned-") || !strings.Contains(got["code"], "#handed-over-") || !strings.Contains(got["work"], "#edited-") {
		t.Fatalf("改人的傳話：%+v", got)
	}
	mail.sent = nil
	if _, err := m.Done(ctx, g.ID, "", "owner(web)"); err != nil || len(mail.sent) != 2 {
		t.Fatalf("標完成每一位都要知道：%v %+v", err, mail.sent)
	}
	stored, err := m.Get(ctx, g.ID)
	if err != nil || !reflect.DeepEqual(stored.Agents, []string{"work", "life"}) {
		t.Fatalf("要存起來：%+v %v", stored, err)
	}
	// 秘書回報達成：一起負責的那位也要知道，回報的人自己不用。
	if _, err := m.Reopen(ctx, g.ID, "owner(web)"); err != nil {
		t.Fatal(err)
	}
	mail.sent = nil
	if _, err := m.Done(ctx, g.ID, "都清空了", "work"); err != nil || len(mail.sent) != 1 || mail.sent[0].To != "life" {
		t.Fatalf("回報完成要告訴另一位：%v %+v", err, mail.sent)
	}
}

// 主人標完成：說明可以不寫、不發通知給主人自己；重新打開回到進行中、原本的說明留在紀錄，之後還能再完成。
func TestOwnerFinishesAndReopensGoal(t *testing.T) {
	m, mail, n, g := editFixture(t)
	if _, err := m.Reopen(ctx, g.ID, "owner(web)"); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("進行中的不用重新打開：%v", err)
	}
	notices := len(n.sent)
	done, err := m.Done(ctx, g.ID, "", "owner(web)")
	if err != nil || done.State != sdk.GoalStateDone || done.Summary == "" || done.EndedBy != "owner(web)" || done.EndedAt.IsZero() {
		t.Fatalf("主人標完成：%+v %v", done, err)
	}
	if len(n.sent) != notices || len(mail.sent) != 1 || mail.sent[0].To != "code" {
		t.Fatalf("主人自己標的：通知 %d 傳話 %+v", len(n.sent)-notices, mail.sent)
	}
	open, err := m.Reopen(ctx, g.ID, "owner(web)")
	if err != nil || open.State != sdk.GoalStateActive || open.Summary != "" || open.EndedBy != "" || !open.EndedAt.IsZero() {
		t.Fatalf("重新打開：%+v %v", open, err)
	}
	if e := open.Edits[0]; !reflect.DeepEqual(e.Changed, []string{"state"}) || e.State != sdk.GoalStateDone || e.Summary != done.Summary {
		t.Fatalf("紀錄：%+v", e)
	}
	if _, err := m.Done(ctx, g.ID, "這次真的好了", "owner(web)"); err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 3 || mail.sent[0].IdempotencyKey == mail.sent[2].IdempotencyKey {
		t.Fatalf("再完成一次要再傳一則：%+v", mail.sent)
	}
}

// 按過「不要」的提案重新打開＝主人現在同意：補上確認時間與確認的人。
func TestReopenDeclinedProposalConfirms(t *testing.T) {
	m, _, _, _ := fixture(t)
	g := respond(t, m, propose(t, m), "不要", "owner(test)")
	out, err := m.Reopen(ctx, g.ID, "owner(web)")
	if err != nil || out.State != sdk.GoalStateActive || out.ConfirmedBy != "owner(web)" || out.ConfirmedAt.IsZero() {
		t.Fatalf("%+v %v", out, err)
	}
}

// 期間目標：只改原話時標題跟著換；不傳話；同一期有別的方向也能重新打開。
func TestPeriodGoalEditAndReopen(t *testing.T) {
	m, mail, _, _ := editFixture(t)
	mk := func(text string) Goal {
		t.Helper()
		g, err := m.Create(ctx, CreateSpec{Text: text, Criteria: "看得到", Period: "2027-01", Agent: "code", By: "owner(web)"})
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := mk("整理房間")
	g, err := m.Update(ctx, UpdateSpec{ID: g.ID, Text: ptr("整理書房"), By: "owner(web)"})
	if err != nil || g.Title != "整理書房" || g.Edits[0].Title != "整理房間" {
		t.Fatalf("標題要跟著原話：%+v %v", g, err)
	}
	if _, err := m.Withdraw(ctx, g.ID, "owner(web)"); err != nil {
		t.Fatal(err)
	}
	mk("運動")
	if g, err = m.Reopen(ctx, g.ID, "owner(web)"); err != nil || g.State != sdk.GoalStateActive {
		t.Fatalf("%+v %v", g, err)
	}
	if len(mail.sent) != 0 {
		t.Fatalf("期間目標不傳話：%+v", mail.sent)
	}
}

// 已封存的不能重新打開。
func TestArchivedGoalCannotReopen(t *testing.T) {
	m, h, _, _ := fixture(t)
	g := active(t, m)
	if _, err := m.Withdraw(ctx, g.ID, "owner(web)"); err != nil {
		t.Fatal(err)
	}
	if err := h.Vault.ArchiveNow(ctx, "goal", g.ID, "system"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Reopen(ctx, g.ID, "owner(web)"); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("封存的重新打開了：%v", err)
	}
}
