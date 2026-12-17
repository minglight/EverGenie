package sdk

import (
	"context"
	"time"
)

type GoalState string

const (
	GoalStateDraft     GoalState = "draft"
	GoalStateActive    GoalState = "active"
	GoalStateDone      GoalState = "done"
	GoalStateWithdrawn GoalState = "withdrawn"
)

// PeriodKind 是期間目標的長度（DEV-179）：年（period 寫 2027）、季（2027-Q1）、月（2027-01）。
type PeriodKind string

const (
	PeriodKindYear    PeriodKind = "year"
	PeriodKindQuarter PeriodKind = "quarter"
	PeriodKindMonth   PeriodKind = "month"
)

type ActionClass string

const (
	ActionClassRead         ActionClass = "read"
	ActionClassWrite        ActionClass = "write"
	ActionClassCommit       ActionClass = "commit"
	ActionClassPush         ActionClass = "push"
	ActionClassDelete       ActionClass = "delete"
	ActionClassSendExternal ActionClass = "send_external"
	ActionClassSpend        ActionClass = "spend"
	ActionClassSettings     ActionClass = "settings"
)

type ActionVerdict string

const (
	ActionVerdictAllow ActionVerdict = "allow"
	ActionVerdictDeny  ActionVerdict = "deny"
	ActionVerdictAsk   ActionVerdict = "ask"
)

type PlanbookEntry struct {
	At   time.Time `json:"at,omitempty"`
	By   string    `json:"by,omitempty"`
	Note string    `json:"note,omitempty"`
}
type Goal struct {
	ID          string          `json:"id,omitempty"`
	Title       string          `json:"title,omitempty"`
	Text        string          `json:"text,omitempty"`
	Criteria    string          `json:"criteria,omitempty"` // 驗收條件：怎樣算達成（主人給的，跟原文一樣生效後不能改；2026-11-01 法律第 4 條）
	Agent       string          `json:"agent,omitempty"`
	State       GoalState       `json:"state,omitempty"`
	Notice      string          `json:"notice,omitempty"`
	ConfirmedAt time.Time       `json:"confirmed_at,omitempty"`
	ConfirmedBy string          `json:"confirmed_by,omitempty"`
	EndedAt     time.Time       `json:"ended_at,omitempty"`
	EndedBy     string          `json:"ended_by,omitempty"`
	Summary     string          `json:"summary,omitempty"`
	Planbook    string          `json:"planbook,omitempty"`
	PlanbookLog []PlanbookEntry `json:"planbook_log,omitempty"`
	By          string          `json:"by,omitempty"`
	CreatedAt   time.Time       `json:"created_at,omitempty"`
	UpdatedAt   time.Time       `json:"updated_at,omitempty"`
	// 期間目標（DEV-179）：2027（年）、2027-Q1（季）、2027-01（月）；空＝一般的 Goal。同一期最多一個進行中。
	Period string `json:"period,omitempty"`
	// 下面三個是伺服器算的（不存）：期間的長度；現在（家的時區）落在這一期而且進行中＝現在這一期；期間過了還在進行中＝period_over。
	PeriodKind    PeriodKind `json:"period_kind,omitempty"`
	PeriodCurrent bool       `json:"period_current,omitempty"`
	PeriodOver    bool       `json:"period_over,omitempty"`
}
type GoalsAPI interface {
	Propose(context.Context, *GoalsProposeRequest) (*GoalsProposeResponse, error)
	Create(context.Context, *GoalsCreateRequest) (*GoalsCreateResponse, error)
	Get(context.Context, *GoalsGetRequest) (*GoalsGetResponse, error)
	List(context.Context, *GoalsListRequest) (*GoalsListResponse, error)
	UpdatePlanbook(context.Context, *GoalsUpdatePlanbookRequest) (*GoalsUpdatePlanbookResponse, error)
	Done(context.Context, *GoalsDoneRequest) (*GoalsDoneResponse, error)
	Withdraw(context.Context, *GoalsWithdrawRequest) (*GoalsWithdrawResponse, error)
	// Periods 列現在的年、季、月期間目標與各自底下沒結束的任務單、待辦數，加上期間過了還沒結的（DEV-179）。
	Periods(context.Context, *GoalsPeriodsRequest) (*GoalsPeriodsResponse, error)
}
type GoalsProposeRequest struct {
	Title    string `json:"title,omitempty"`
	Text     string `json:"text,omitempty"`
	Criteria string `json:"criteria,omitempty"` // 必填：驗收條件（怎樣算達成）
	Agent    string `json:"agent,omitempty"`
	By       *Actor `json:"by,omitempty"`
}
type GoalsProposeResponse struct {
	Goal *Goal `json:"goal,omitempty"`
}

// GoalsCreateRequest 是主人直接開 Goal（D-39）：只有 by 是 owner(…) 才行，建好就是 active。
// Agent 是負責的秘書（職位 id 或名字，2026-11-01 加）；空的＝不指定，由接力的秘書自己判斷。
// 期間目標（Period 有值，DEV-179）：驗收條件一樣必填、標題沒給就用原話第一行；秘書替主人記下他在對話裡說的目標，
// 原話與驗收條件都照抄並設 FromOwner，一樣直接生效（不另發確認通知）。
type GoalsCreateRequest struct {
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	Criteria  string `json:"criteria,omitempty"` // 驗收條件（怎樣算達成）：必填（期間目標也是）
	Agent     string `json:"agent,omitempty"`
	Period    string `json:"period,omitempty"`     // 2027、2027-Q1、2027-01
	FromOwner bool   `json:"from_owner,omitempty"` // 秘書照抄主人說的期間目標與驗收條件（只收期間目標）
	By        *Actor `json:"by,omitempty"`
}
type GoalsCreateResponse struct {
	Goal *Goal `json:"goal,omitempty"`
}

type GoalsGetRequest struct {
	ID string `json:"id,omitempty"`
}
type GoalsGetResponse struct {
	Goal *Goal `json:"goal,omitempty"`
}
type GoalsListRequest struct {
	States []GoalState `json:"states,omitempty"`
}
type GoalsListResponse struct {
	Goals []Goal `json:"goals,omitempty"`
}
type GoalsUpdatePlanbookRequest struct {
	ID   string `json:"id,omitempty"`
	Body string `json:"body,omitempty"`
	Note string `json:"note,omitempty"`
	By   *Actor `json:"by,omitempty"`
}
type GoalsUpdatePlanbookResponse struct {
	Goal *Goal `json:"goal,omitempty"`
}
type GoalsDoneRequest struct {
	ID      string `json:"id,omitempty"`
	Summary string `json:"summary,omitempty"`
	By      *Actor `json:"by,omitempty"`
}
type GoalsDoneResponse struct {
	Goal *Goal `json:"goal,omitempty"`
}
type GoalsWithdrawRequest struct {
	ID string `json:"id,omitempty"`
	By *Actor `json:"by,omitempty"`
}
type GoalsWithdrawResponse struct {
	Goal *Goal `json:"goal,omitempty"`
}

type GoalsPeriodsRequest struct{} // 「現在」由伺服器的時鐘與家的時區決定

// PeriodGoal 是一個期間目標與掛在它底下、還沒結束的任務單與待辦數。
type PeriodGoal struct {
	Goal          *Goal `json:"goal,omitempty"`
	OpenTasks     int32 `json:"open_tasks"`
	OpenReminders int32 `json:"open_reminders"`
}

// PeriodGoals 是現在這一期的年、季、月期間目標（各最多一個，沒有就不給）。
type PeriodGoals struct {
	Year    *PeriodGoal `json:"year,omitempty"`
	Quarter *PeriodGoal `json:"quarter,omitempty"`
	Month   *PeriodGoal `json:"month,omitempty"`
}

type GoalsPeriodsResponse struct {
	Current *PeriodGoals `json:"current,omitempty"`
	// 期間過了還在進行中的期間目標（period_over），舊的在前：月初對上一期做到了沒用。
	Overdue []Goal `json:"overdue,omitempty"`
}
