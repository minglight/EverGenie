// Package focus — 說明卡 ai_docs/modules/tasks.md（TSK-34、TSK-35）。
//
// 首頁「今天三件」的名單（DEV-180）：每天（家的時區）第一次讀時照 tasks/priority 的排序挑最多 3 件，
// 存在 runtime/focus/today.json，之後整天照這份回；做完的留著、不自動補；主人可以放進來、拿掉（自動補下一件）、再挑一件。
// 名單只記「哪幾件、怎麼進來的」，每次回傳都帶那幾件現在的資料（讀任務單與待辦，不另存一份）。
package focus
