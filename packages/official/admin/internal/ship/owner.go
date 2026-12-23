package ship

import (
	"context"
	"strings"

	"github.com/minglight/evergenie/sdk"
)

// OwnerCheck 判斷一則 approve 通知的回答是不是主人本人在看板按的。
type OwnerCheck interface {
	// CanProve：這個家的通知有沒有可靠的證據。沒有就不問「要不要上」，免得主人按了卻不算數。
	CanProve() bool
	// Verify 回是不是主人本人；不是或看不出來時附白話原因。
	Verify(ctx context.Context, n *sdk.Notification) (bool, string)
}

// noProof 是現在唯一的正式實作：一律當作沒有主人的同意。
//
// 為什麼：核心的通知回答（/api/notify/answer）把請求自己報的 by 與 via 照收，看板與本機的 api.sock 走同一個處理，
// 同一個帳號底下的任何程式都能說自己是 owner(web)、按了按鈕；回答存下來時也只有 text、at、via，沒有留是誰答的。
// 等核心能分辨「真的從看板按的」（例如回答存下看板驗過的身分、socket 來的不能自稱主人），再加一個會驗的實作換掉它。
type noProof struct{}

func (noProof) CanProve() bool { return false }
func (noProof) Verify(context.Context, *sdk.Notification) (bool, string) {
	return false, "現在分不出按鈕是不是主人本人按的，所以不算數"
}

const (
	optShip = "好，上線"
	optDrop = "不要上"
	optSeen = "知道了"
)

// refused：說不要的話不用驗是誰說的——停下來永遠是安全的那一邊。
func refused(n *sdk.Notification) bool {
	return n != nil && n.Answer != nil && strings.TrimSpace(n.Answer.Text) == optDrop
}

func agreed(n *sdk.Notification) bool {
	return n != nil && n.Answer != nil && strings.TrimSpace(n.Answer.Text) == optShip
}
