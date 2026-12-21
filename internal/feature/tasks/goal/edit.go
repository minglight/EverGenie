package goal

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 主人改 Goal（DEV-183，GOL-18、GOL-19）：內容（標題、原文、驗收條件、負責秘書）與重新打開。
// 法律第 4 條：生效後只有主人能改；每次改都在 edits 留下改之前的值，並告訴負責的秘書。

// ownerDoneSummary 是主人自己標完成、沒寫說明時記的完成說明（schema：done 一定要有 summary）。
const ownerDoneSummary = "主人標成完成"

// resolveAgents 把名字或職位 id 對成名冊上的職位 id，空白與重複的略過；一位都沒有＝不指定，記成操作的人。
func (m *Module) resolveAgents(ctx context.Context, names []string, by string) ([]string, error) {
	var out []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if m.d.Agents != nil {
			id, ok := m.d.Agents.Resolve(ctx, name)
			if !ok {
				return nil, platform.Invalid("agent", "名冊上沒有這位秘書")
			}
			name = id
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		out = []string{by}
	}
	return out, nil
}

// setAgents 記下負責的秘書：agent 是第一位（回報達成、開專屬對話），好幾位時 agents 記全部。
func setAgents(g *sdk.Goal, agents []string) {
	g.Agent, g.Agents = agents[0], nil
	if len(agents) > 1 {
		g.Agents = agents
	}
}

// agentsOf 是全部負責的秘書；沒指定時是開的主人（owner(…)）。
func agentsOf(g *sdk.Goal) []string {
	if len(g.Agents) > 0 {
		return g.Agents
	}
	return []string{g.Agent}
}

// Update 改進行中 Goal 的內容。沒有真的改到東西就原樣回、不寫檔、不傳話。
func (m *Module) Update(ctx context.Context, s UpdateSpec) (Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	if !platform.IsOwner(s.By) {
		return nil, platform.Forbidden("只有主人能改 Goal 的內容；覺得要改就問主人")
	}
	g, r, err := m.load(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	switch g.State {
	case sdk.GoalStateActive:
	case sdk.GoalStateDraft:
		return nil, platform.Conflict("這個 Goal 還沒確認，先確認才能改")
	default:
		return nil, platform.Conflict("已經結束的 Goal 要先重新打開才能改")
	}
	edit := sdk.GoalEdit{At: m.d.Clock.Now().In(m.loc), By: s.By}
	oldAgents := agentsOf(g)
	if s.Text != nil && strings.TrimSpace(*s.Text) != strings.TrimSpace(g.Text) {
		if strings.TrimSpace(*s.Text) == "" {
			return nil, platform.Invalid("text", "請寫要做到什麼")
		}
		// 期間目標的標題本來就是原話第一行：只改原話時標題跟著換，主人另外取過的不動。
		if s.Title == nil && g.Period != "" && g.Title == titleFrom(g.Text) {
			title := titleFrom(*s.Text)
			s.Title = &title
		}
		edit.Changed, edit.Text = append(edit.Changed, "text"), g.Text
		g.Text = *s.Text
	}
	if s.Title != nil && strings.TrimSpace(*s.Title) != g.Title {
		if strings.TrimSpace(*s.Title) == "" {
			return nil, platform.Invalid("title", "請填寫 Goal 標題")
		}
		edit.Changed, edit.Title = append(edit.Changed, "title"), g.Title
		g.Title = strings.TrimSpace(*s.Title)
	}
	if s.Criteria != nil && strings.TrimSpace(*s.Criteria) != g.Criteria {
		if strings.TrimSpace(*s.Criteria) == "" {
			return nil, platform.Invalid("criteria", criteriaHint)
		}
		edit.Changed, edit.Criteria = append(edit.Changed, "criteria"), g.Criteria
		g.Criteria = strings.TrimSpace(*s.Criteria)
	}
	if s.Agents != nil {
		agents, err := m.resolveAgents(ctx, *s.Agents, s.By)
		if err != nil {
			return nil, err
		}
		// 本來就沒指定、這次也沒指定：不算改（owner(web) 跟 owner(cli) 不用換來換去）。
		if !slices.Equal(agents, oldAgents) && (!platform.IsOwner(agents[0]) || !platform.IsOwner(oldAgents[0])) {
			edit.Changed, edit.Agents = append(edit.Changed, "agents"), oldAgents
			setAgents(g, agents)
		}
	}
	if len(edit.Changed) == 0 {
		annotate(g, edit.At)
		return g, nil
	}
	g.Edits = append(g.Edits, edit)
	g, err = m.save(ctx, g, r, s.By)
	if err != nil {
		return nil, err
	}
	m.publish(ctx, g, s.By)
	var added []string
	for _, agent := range agentsOf(g) {
		if !slices.Contains(oldAgents, agent) {
			added = append(added, agent)
			continue
		}
		m.tell(ctx, g, agent, "edited", "主人改了這個 Goal（"+changedText(edit.Changed)+"），之後照新的做："+"\n"+contentLines(g)+"\n"+teamLine(g, agent))
	}
	for _, agent := range oldAgents {
		if !slices.Contains(agentsOf(g), agent) {
			m.tell(ctx, g, agent, "handed-over", "主人把這個 Goal 改給別人負責了，你不用再接力。")
		}
	}
	m.tellAssigned(ctx, g, added, s.By)
	return g, nil
}

// Reopen 把已完成或已收回的 Goal 變回進行中；原本的完成說明留在 edits。
func (m *Module) Reopen(ctx context.Context, id, by string) (Goal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	if !platform.IsOwner(by) {
		return nil, platform.Forbidden("只有主人能重新打開 Goal")
	}
	g, r, err := m.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if g.State != sdk.GoalStateDone && g.State != sdk.GoalStateWithdrawn {
		return nil, platform.Conflict("這個 Goal 還沒結束，不用重新打開")
	}
	if r.Archived {
		return nil, platform.Conflict("這個 Goal 結束超過 30 天、已經封存了，要繼續請另開一個")
	}
	now := m.d.Clock.Now().In(m.loc)
	g.Edits = append(g.Edits, sdk.GoalEdit{At: now, By: by, Changed: []string{"state"}, State: g.State, Summary: g.Summary})
	g.State, g.Summary, g.EndedBy = sdk.GoalStateActive, "", ""
	g.EndedAt = time.Time{}
	if g.ConfirmedAt.IsZero() { // 當初按「不要」的提案：重新打開就是主人現在同意
		g.ConfirmedAt, g.ConfirmedBy = now, by
	}
	g, err = m.save(ctx, g, r, by)
	if err != nil {
		return nil, err
	}
	m.publish(ctx, g, by)
	m.tellChange(ctx, g, "reopened", "主人把這個 Goal 重新打開了，請接著做到達成（先看 Planbook 做到哪）。\n"+contentLines(g))
	return g, nil
}

// changedText 是「改了哪些」的白話。
func changedText(fields []string) string {
	names := map[string]string{"title": "標題", "text": "要做到什麼", "criteria": "驗收條件", "agents": "負責的秘書"}
	var out []string
	for _, key := range []string{"title", "text", "criteria", "agents"} {
		if slices.Contains(fields, key) {
			out = append(out, names[key])
		}
	}
	return strings.Join(out, "、")
}

func contentLines(g *sdk.Goal) string {
	return "要做到什麼：" + g.Text + "\n" + strings.TrimSuffix(criteriaLine(g), "\n")
}

// teamLine 是好幾位一起負責時怎麼分工的那一行；只有一位就沒有。
func teamLine(g *sdk.Goal, to string) string {
	if len(g.Agents) < 2 {
		return ""
	}
	others := slices.DeleteFunc(slices.Clone(g.Agents), func(a string) bool { return a == to })
	line := "跟你一起負責的還有 " + strings.Join(others, "、") + "：各做自己那方面，先傳話說好誰做什麼；Planbook 共用一份，寫之前先 evergenie goal show " + g.ID + " 讀最新的、別蓋掉別人那段。"
	if to == g.Agent {
		return line + "全部達成後由你用 goal done 回報。"
	}
	return line + "你那部分做完告訴 " + g.Agent + "，由她回報達成。"
}

// tellAssigned 告訴這些秘書主人指定她們負責（GOL-12）。
func (m *Module) tellAssigned(ctx context.Context, g *sdk.Goal, agents []string, by string) {
	for _, agent := range agents {
		if agent == by { // 秘書替主人記、自己負責的不用再告訴自己
			continue
		}
		text := "主人指定你負責這個 Goal。\n" + contentLines(g) + "\n" +
			"請自己做到達成（要分頭做就開 subagent，不派單給別的秘書）；先看 Planbook 做到哪，把步驟與進度寫進去（evergenie goal planbook " + g.ID + "）。"
		if line := teamLine(g, agent); line != "" {
			text += line
		} else {
			text += "做完用 goal done 回報。"
		}
		m.tell(ctx, g, agent, "assigned", text)
	}
}

// tellChange 告訴每一位負責的秘書主人動了這個 Goal。
func (m *Module) tellChange(ctx context.Context, g *sdk.Goal, kind, text string) {
	for _, agent := range agentsOf(g) {
		m.tell(ctx, g, agent, kind, text)
	}
}

// tell 送一則 routine 給某位秘書；Goal 已經存好了，傳不出去只記 WARN。沒指定秘書（owner(…)）不傳；
// 期間目標是主人自己的方向，也不傳（GOL-15）。
func (m *Module) tell(ctx context.Context, g *sdk.Goal, to, kind, text string) {
	if m.d.Mail == nil || g.Period != "" || to == "" || platform.IsOwner(to) {
		return
	}
	_, err := m.d.Mail.Send(ctx, &sdk.Envelope{
		Kind: sdk.EnvelopeKindRoutine, Route: sdk.EnvelopeRouteCore, From: "system", To: to,
		Body: "［" + g.ID + "］「" + g.Title + "」：" + text,
		// 冪等鍵帶收的人與改過的次數：好幾位各收一則；完成、重新打開、再完成是不同的事，各送一則。
		IdempotencyKey: g.ID + "#" + kind + "-" + to + "-" + strconv.Itoa(len(g.Edits)),
	})
	if err != nil && m.log != nil {
		m.log.Warn("主人改了 Goal，沒傳給負責的秘書", "goal", g.ID, "agent", to, "error", err)
	}
}
