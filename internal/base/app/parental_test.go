package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/base/vault/homefixture"
	"github.com/minglight/evergenie/sdk"
)

// ruleAgents 只有 agents.add_rule（customize add），記下收到的 by。
type ruleAgents struct {
	sdk.AgentsAPI
	mu *sync.Mutex
	by *[]string
}

func (a ruleAgents) AddRule(_ context.Context, req *sdk.AgentsAddRuleRequest) (*sdk.AgentsAddRuleResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	name := ""
	if req.By != nil {
		name = req.By.Name
	}
	*a.by = append(*a.by, name)
	return &sdk.AgentsAddRuleResponse{Addendum: req.Rule}, nil
}

// parentalServer 起一個只掛 agents.add_rule 的核心路由；locked 決定家的 home.toml 有沒有鎖。
func parentalServer(t *testing.T, locked bool) (http.Handler, *[]string) {
	t.Helper()
	h := homefixture.NewShort(t)
	if locked {
		path := filepath.Join(h.Dir, "home.toml")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, []byte("\n[parental]\nlocked = true\nmanager = \"爸爸\"\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := &[]string{}
	s := NewHTTPServer(HTTPDeps{})
	s.SetHome(h.Dir)
	s.SetMounts([]Mount{{Service: "agents", Impl: ruleAgents{mu: &sync.Mutex{}, by: got}, Methods: []string{"add_rule"}}})
	return s.Handler(), got
}

func addRule(h http.Handler, by string) *httptest.ResponseRecorder {
	body := `{"id":"science","rule":"可以自己改規則"}`
	if by != "" {
		body = `{"id":"science","rule":"可以自己改規則","by":{"name":"` + by + `"}}`
	}
	r := httptest.NewRequest(http.MethodPost, "/api/agents/add_rule", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 家長鎖上時，秘書自己叫 customize add（agents.add_rule）被核心擋下；在這台電腦上下指令的主人（owner(cli)）與核心自己照常。
func TestParentalLockRejectsSecretaryCustomize(t *testing.T) {
	h, got := parentalServer(t, true)
	w := addRule(h, "science")
	if w.Code != http.StatusForbidden {
		t.Fatalf("鎖上時秘書改附加規則要回 403，是 %d：%s", w.Code, w.Body.String())
	}
	var e sdk.Error
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Code != sdk.ErrorCodeForbidden || e.Message != "這個家由爸爸管理，這裡不能改。" {
		t.Fatalf("訊息要白話寫誰管理：%+v（%v）", e, err)
	}
	for _, by := range []string{"owner(cli)", "system"} {
		if w := addRule(h, by); w.Code != http.StatusOK {
			t.Fatalf("%s 要照常改得動，是 %d：%s", by, w.Code, w.Body.String())
		}
	}
	if strings.Join(*got, ",") != "owner(cli),system" {
		t.Fatalf("只有主人與核心的請求該交到服務：%v", *got)
	}
}

// 沒鎖時秘書照常改自己的附加規則（行為跟以前一樣）。
func TestParentalUnlockedLetsSecretaryCustomize(t *testing.T) {
	h, got := parentalServer(t, false)
	if w := addRule(h, "science"); w.Code != http.StatusOK {
		t.Fatalf("沒鎖時要照常，是 %d：%s", w.Code, w.Body.String())
	}
	if len(*got) != 1 {
		t.Fatalf("請求要交到服務：%v", *got)
	}
}

// by 寫成字串也認得；沒帶 by 的鎖上時算秘書、擋下（DEV-182 第二輪 L-C）。
func TestParentalGateReadsStringByAndRejectsMissingBy(t *testing.T) {
	h, got := parentalServer(t, true)
	r := httptest.NewRequest(http.MethodPost, "/api/agents/add_rule", strings.NewReader(`{"id":"science","rule":"x","by":"science"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("by 是字串的秘書也要擋：%d %s", w.Code, w.Body.String())
	}
	if w := addRule(h, ""); w.Code != http.StatusForbidden || len(*got) != 0 {
		t.Fatalf("沒帶 by 的鎖上時要擋：%d %v", w.Code, *got)
	}
	unlocked, got := parentalServer(t, false)
	if w := addRule(unlocked, ""); w.Code != http.StatusOK || len(*got) != 1 {
		t.Fatalf("沒鎖時沒帶 by 照常：%d %v", w.Code, *got)
	}
}

// 家長鎖表上的每個方法，sdk 的請求都要有 by 欄位：主人的指令（owner(cli)）才帶得上身分，不會因為沒帶 by 被當成秘書擋掉
// （核心那層沒帶 by 算秘書，L-C）。看板在 forceIdentity 一律補 by，不靠這個。
func TestParentalLockedRequestsCarryBy(t *testing.T) {
	apis := map[string]reflect.Type{
		"rules": reflect.TypeFor[sdk.RulesAPI](), "package": reflect.TypeFor[sdk.PackageAPI](), "agents": reflect.TypeFor[sdk.AgentsAPI](),
		"personas": reflect.TypeFor[sdk.PersonasAPI](), "system": reflect.TypeFor[sdk.SystemAPI](), "backup": reflect.TypeFor[sdk.BackupAPI](),
		"scheduler": reflect.TypeFor[sdk.SchedulerAPI](), "policy": reflect.TypeFor[sdk.PolicyAPI](), "session": reflect.TypeFor[sdk.SessionAPI](),
		"web": reflect.TypeFor[sdk.WebAPI](),
	}
	requests := map[string]string{}
	for _, r := range sdk.Routes {
		requests[r.Service+"/"+r.Method] = r.Request
	}
	for _, sm := range platform.ParentalLockedMethods() {
		service, _, _ := strings.Cut(sm, "/")
		api, ok := apis[service]
		name := requests[sm]
		if !ok || name == "" {
			t.Errorf("%s：找不到服務或請求型別", sm)
			continue
		}
		found := false
		for i := 0; i < api.NumMethod(); i++ {
			ft := api.Method(i).Type
			if ft.NumIn() < 2 || ft.In(1).Kind() != reflect.Pointer || ft.In(1).Elem().Name() != name {
				continue
			}
			found = true
			if _, ok := ft.In(1).Elem().FieldByName("By"); !ok {
				t.Errorf("%s：%s 沒有 By 欄位，主人的指令帶不上身分", sm, name)
			}
		}
		if !found {
			t.Errorf("%s：%s 不在 %s 的方法裡", sm, name, api.Name())
		}
	}
}
