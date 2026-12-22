package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// parentalGate 是家長鎖在核心 API 的那一層（DEV-182，APP 說明卡）：家鎖上時，秘書身分（by 不是主人、也不是 system）
// 呼叫 platform.ParentalBlocks 命中的方法（改附加規則、名冊、角色、權限、套件、排程、家的設定、核准權限申請…）一律回 403。
// 主人（owner(cli) 在這台電腦上下指令、owner(web) 經看板——看板自己另外擋）與核心自己（system）照常。
// 沒帶 by 的請求當成秘書擋；身分是呼叫的人自己報的，所以這只是第二道保險，
// 真正的鎖在引擎（EngineStartRequest.Locked）。鎖不鎖每個請求看一次 home.toml（platform.ParentalWatch）。
func (s *HTTPServer) parentalGate(next *http.ServeMux) http.Handler {
	return gatedMux{ServeMux: next, serve: func(w http.ResponseWriter, r *http.Request) {
		service, method, ok := apiMethod(r.URL.Path)
		if !ok || !platform.ParentalBlocksAny(service, method) {
			next.ServeHTTP(w, r)
			return
		}
		home := s.homeDir()
		p := s.parental.Get(home)
		if !p.Locked {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeAPIError(w, &sdk.Error{Code: sdk.ErrorCodeInvalid, Message: "讀不到請求內容"})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		// 沒帶 by 算秘書（最嚴，DEV-182 第二輪 L-C）：表上的方法核心的指令都會帶 by（主人是 owner(cli)），
		// 看板在 forceIdentity 一律補上 owner(web)；沒帶的只會是自己組請求的人。
		if who := actorOf(body); !platform.IsOwnerOrSystem(who) && platform.ParentalBlocks(service, method, body) {
			writeAPIError(w, &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: platform.ParentalMessage(p)})
			return
		}
		next.ServeHTTP(w, r)
	}}
}

// gatedMux 是包了家長鎖的路由：請求先過關卡；Handler(r)（查某條路徑交給誰）照原本的 ServeMux 回答。
type gatedMux struct {
	*http.ServeMux
	serve http.HandlerFunc
}

func (g gatedMux) ServeHTTP(w http.ResponseWriter, r *http.Request) { g.serve(w, r) }

func (s *HTTPServer) homeDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home
}

// apiMethod 從 /api/<服務>/<方法> 拿出服務與方法。
func apiMethod(p string) (service, method string, ok bool) {
	rest, ok := strings.CutPrefix(p, "/api/")
	if !ok {
		return "", "", false
	}
	service, method, ok = strings.Cut(rest, "/")
	if !ok || service == "" || method == "" || strings.Contains(method, "/") {
		return "", "", false
	}
	return service, method, true
}

// actorOf 讀請求的 by：sdk 大多是 {"by":{"name":…}}，少數是字串；沒有或解不開回空字串。
func actorOf(body []byte) string {
	var req struct {
		By json.RawMessage `json:"by"`
	}
	if json.Unmarshal(body, &req) != nil || len(req.By) == 0 {
		return ""
	}
	var actor sdk.Actor
	if json.Unmarshal(req.By, &actor) == nil {
		return strings.TrimSpace(actor.Name)
	}
	var name string
	if json.Unmarshal(req.By, &name) == nil {
		return strings.TrimSpace(name)
	}
	return ""
}

func writeAPIError(w http.ResponseWriter, e *sdk.Error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(sdk.HTTPStatus(e.Code))
	// 寫失敗代表對方已經斷線，沒有別的回應可送。
	_ = json.NewEncoder(w).Encode(e)
}
