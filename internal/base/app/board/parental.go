package board

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 家長鎖（DEV-182，board 說明卡 WEB-203）：家鎖上時（home.toml [parental] locked），看板上的主人（owner(web)，其實是孩子）
// 不能改「秘書能做什麼」。哪些方法算是 platform.ParentalBlocks 那一張表（單一正本，核心 API 對秘書也用同一張）；
// 這裡另外加看板自己的兩個上傳入口：角色匯入、整個家的備份還原；還有看板登入的設定（改密碼、移掉信任的裝置、登出別的登入），
// 那是「誰進得來」，跟表上的 web.set_owner_login 同一類。記住這台裝置（trust_device，要先打對密碼）照常。看板上不做解鎖：要改就在那台電腦上下指令。
// 鎖不鎖每個請求看一次 home.toml（platform.ParentalWatch），改了不用重開。

// parentalUploads 是鎖上時不收的上傳入口。
var parentalUploads = map[string]bool{personaUploadPath: true, homeBackupUploadPath: true}

// parentalBlocked：鎖上而且這個方法在表上，就回 403 與白話訊息，回 true（已經回應了）。
func (m *Module) parentalBlocked(w http.ResponseWriter, service, method string, body []byte) bool {
	if !platform.ParentalBlocksAny(service, method) {
		return false
	}
	p := m.parental.Get(m.homeDir())
	if !p.Locked || !platform.ParentalBlocks(service, method, body) {
		return false
	}
	writeJSONError(w, &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: platform.ParentalMessage(p)})
	return true
}

// parentalAnswerSources 是鎖上時看板不能回答的通知來源：權限申請（核准就套用）與認領職位（按「好」就建秘書、指派角色），
// 回答了就會改「秘書能做什麼」。核心那邊（requests、packages 聽 notice.answered）鎖上時也不動作，這裡是第一道。
var parentalAnswerSources = map[string]bool{sdk.NotifySourcePolicy: true, sdk.NotifySourcePackage: true}

// parentalAnswerBlocked：鎖上時 notify.answer 回答的是權限申請或認領職位的通知，回 403（DEV-182 第二輪 M-A）。
// 通知的來源向核心查（notify.get）；查不到（通知不在、核心沒回）也擋——寧可擋，查不到的通知本來也答不了。
func (m *Module) parentalAnswerBlocked(w http.ResponseWriter, r *http.Request, service, method string, body []byte) bool {
	if service != "notify" || method != "answer" {
		return false
	}
	p := m.parental.Get(m.homeDir())
	if !p.Locked {
		return false
	}
	var req struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &req)
	if src, ok := m.noticeSource(r.Context(), req.ID); ok && !parentalAnswerSources[src] {
		return false
	}
	writeJSONError(w, &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: platform.ParentalMessage(p)})
	return true
}

// noticeSource 在行程內向核心查一則通知的來源（notify.get，以看板身分）；查不到回 ok=false。
func (m *Module) noticeSource(ctx context.Context, id string) (string, bool) {
	target := m.api()
	if target == nil || id == "" {
		return "", false
	}
	b, err := json.Marshal(map[string]any{"id": id, "by": map[string]string{"name": boardActor}})
	if err != nil {
		return "", false
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/notify/get", bytes.NewReader(b))
	if err != nil {
		return "", false
	}
	r.Header.Set("Content-Type", "application/json")
	rec := &bufferedResponse{header: http.Header{}, code: http.StatusOK}
	target.ServeHTTP(rec, r)
	var resp sdk.NotifyGetResponse
	if rec.code != http.StatusOK || json.Unmarshal(rec.body.Bytes(), &resp) != nil || resp.Notification == nil {
		return "", false
	}
	return resp.Notification.Source, true
}

// bufferedResponse 把行程內呼叫核心的回應收在記憶體裡（noticeSource 用）。
type bufferedResponse struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header         { return b.header }
func (b *bufferedResponse) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *bufferedResponse) WriteHeader(code int)        { b.code = code }

// parentalAuthLocked 是鎖上時不准改的看板登入設定（login.go → serveAuth 的路徑名）。
var parentalAuthLocked = map[string]bool{"set_password": true, "untrust_device": true, "revoke_session": true}

// parentalAuthBlocked：鎖上時改看板登入設定回 403。
func (m *Module) parentalAuthBlocked(w http.ResponseWriter, name string) bool {
	if !parentalAuthLocked[name] {
		return false
	}
	p := m.parental.Get(m.homeDir())
	if !p.Locked {
		return false
	}
	writeJSONError(w, &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: platform.ParentalMessage(p)})
	return true
}

// parentalUploadBlocked：鎖上時角色匯入與備份還原的上傳一律回 403（不讀上傳的內容）。
func (m *Module) parentalUploadBlocked(w http.ResponseWriter, path string) bool {
	if !parentalUploads[path] {
		return false
	}
	p := m.parental.Get(m.homeDir())
	if !p.Locked {
		return false
	}
	writeJSONError(w, &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: platform.ParentalMessage(p)})
	return true
}
