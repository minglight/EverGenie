package sdk

import "context"

// FocusAPI 是首頁「今天三件」的名單（DEV-180）：每天（家的時區）第一次讀時照重要緊急的排序挑最多 3 件存起來，
// 之後整天照這份回、不自動補；做完的留在名單上。主人可以自己放一件進來、把一件拿掉（自動補排序上的下一件）、
// 三件都做完時再挑一件。秘書照主人的話也可以用指令放進來或拿掉，但不能拿掉主人自己放的。
type FocusAPI interface {
	// List 回今天的名單（今天還沒挑就先挑）；跟總覽的 focus 同一份。
	List(context.Context, *FocusListRequest) (*FocusListResponse, error)
	// Add 把一張任務單或一筆一次性的待辦放進今天三件；沒做完的已經 3 件回 CONFLICT。
	Add(context.Context, *FocusAddRequest) (*FocusAddResponse, error)
	// Remove 把一件拿出今天的名單（今天不再挑它），沒做完的不到 3 件就自動補排序上的下一件（換一件）。
	Remove(context.Context, *FocusRemoveRequest) (*FocusRemoveResponse, error)
	// More 照排序再挑一件（沒做完的已經 3 件回 CONFLICT；沒有可挑的不算錯，Added 是空的）。
	More(context.Context, *FocusMoreRequest) (*FocusMoreResponse, error)
}

type FocusListRequest struct{}

type FocusListResponse struct {
	Items []FocusItem `json:"items,omitempty"`
}

// FocusAddRequest：Kind 是 task 或 reminder；空的照 ID 自己找（先找任務單、再找待辦）。
type FocusAddRequest struct {
	Kind FocusKind `json:"kind,omitempty"`
	ID   string    `json:"id,omitempty"`
	By   *Actor    `json:"by,omitempty"`
}

type FocusAddResponse struct {
	Items []FocusItem `json:"items,omitempty"`
}

// FocusRemoveRequest：Kind 空的照 ID 在今天的名單裡找。
type FocusRemoveRequest struct {
	Kind FocusKind `json:"kind,omitempty"`
	ID   string    `json:"id,omitempty"`
	By   *Actor    `json:"by,omitempty"`
}

// FocusRemoveResponse：Added 是自動補上的那件（沒有可補的或還有 3 件沒做完就是空的）。
type FocusRemoveResponse struct {
	Items []FocusItem `json:"items,omitempty"`
	Added *FocusItem  `json:"added,omitempty"`
}

type FocusMoreRequest struct {
	By *Actor `json:"by,omitempty"`
}

// FocusMoreResponse：Added 是挑到的那件；沒有其他標重要的事就是空的。
type FocusMoreResponse struct {
	Items []FocusItem `json:"items,omitempty"`
	Added *FocusItem  `json:"added,omitempty"`
}
