package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

// lockHome 在測試家的 home.toml 加上 [parental] locked = true。
func lockHome(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "home.toml")
	data, err := os.ReadFile(path)
	must(t, err)
	must(t, os.WriteFile(path, append(data, []byte("\n[parental]\nlocked = true\nweb = true\nweb_domains = [\"kids.example.org\"]\n")...), 0o600))
}

// 家長鎖上之後開的對話帶 Locked（引擎照它只放行名單）；沒鎖時不帶。
func TestOpenPassesParentalLock(t *testing.T) {
	f := dispatchSetup(t)
	start := func(name string) *sdk.EngineStartRequest {
		for _, c := range f.e.Calls() {
			if r, ok := c.Request.(*sdk.EngineStartRequest); ok && c.Method == "Start" && r.Name == name {
				return r
			}
		}
		t.Fatalf("%s 沒開", name)
		return nil
	}
	if r := start("code"); r.Locked || r.Web || len(r.WebDomains) > 0 {
		t.Fatalf("沒鎖時不帶 Locked、網站名單：%+v", r)
	}
	lockHome(t, f.h.Dir)
	f.m.config.Sessions.Workdir = t.TempDir() // 設了工作資料夾，鎖上時也不用
	f.open(t, "code-tmp", "code", sdk.SessionKindTemp)
	_, err := f.m.Open(context.Background(), &sdk.SessionOpenRequest{Name: "code-cwd", Agent: "code", Kind: sdk.SessionKindTemp, Cwd: t.TempDir()})
	must(t, err)
	for _, name := range []string{"code-tmp", "code-cwd"} {
		if r := start(name); r.Cwd != f.h.Dir {
			t.Fatalf("鎖上時一律開在家本身（不用設定的工作資料夾、不載入別的資料夾的專案設定）：%s %q", name, r.Cwd)
		}
	}
	if r := start("code-tmp"); !r.Locked || !r.Web || len(r.WebDomains) != 1 || r.WebDomains[0] != "kids.example.org" {
		t.Fatalf("鎖上之後開的對話要帶 Locked 與家長的上網設定：%+v", r)
	}
}

// 家長鎖上時，不管是誰叫的，秘書改設定（權限、帳號、家的設定）的動作一律擋下，說明是家長管理；讀、寫照舊。
func TestCheckActionDeniesSettingsWhenLocked(t *testing.T) {
	f := dispatchSetup(t)
	lockHome(t, f.h.Dir)
	v, reason, err := f.m.CheckAction(context.Background(), "code", sdk.ActionClassSettings, "Bash", "")
	must(t, err)
	if v != sdk.ActionVerdictDeny || reason != "這個家由家長管理，這裡不能改。" {
		t.Fatalf("鎖上時改設定要擋：%s %q", v, reason)
	}
	for _, class := range []sdk.ActionClass{sdk.ActionClassRead, sdk.ActionClassWrite} {
		v, _, err := f.m.CheckAction(context.Background(), "code", class, "tool", "")
		must(t, err)
		if v != sdk.ActionVerdictAllow {
			t.Fatalf("%s 照舊放行，是 %s", class, v)
		}
	}
}
