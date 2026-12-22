package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// [parental] 沒寫＝沒鎖、稱呼「家長」；寫了照讀，manager 太長或多行不收。
func TestParentalConfigDefaultsAndValidation(t *testing.T) {
	h, err := LoadHome(configDir(t, homeConfig))
	if err != nil {
		t.Fatal(err)
	}
	if h.Parental.Locked || h.Parental.ManagerName() != "家長" {
		t.Fatalf("沒寫 [parental] 要是沒鎖、稱呼家長：%+v", h.Parental)
	}
	h, err = LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\nmanager = \" 爸爸 \"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !h.Parental.Locked || h.Parental.ManagerName() != "爸爸" {
		t.Fatalf("照寫的讀（前後空白拿掉）：%+v", h.Parental)
	}
	for _, bad := range []string{"\"" + strings.Repeat("長", 21) + "\"", "\"爸\\n爸\""} {
		_, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\nmanager = "+bad+"\n"))
		if CodeOf(err) != sdk.ErrorCodeInvalid || !strings.Contains(err.Error(), "20 個字") {
			t.Errorf("manager = %s 要回白話的 Invalid：%v", bad, err)
		}
	}
}

// web_domains：網域照寫（轉小寫、去空白）；http://、路徑、萬用字元、空白、重複不收，白話說是第幾項。
func TestParentalWebDomainsValidation(t *testing.T) {
	h, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\nweb = true\nweb_domains = [\" Kids.Example.org \", \"science.example.com\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(h.Parental.WebDomains, ",") != "kids.example.org,science.example.com" {
		t.Fatalf("網域要整理成小寫、去空白：%q", h.Parental.WebDomains)
	}
	for _, bad := range []string{`"https://kids.example.org"`, `"kids.example.org/path"`, `"*.example.org"`, `"localhost"`, `"kids example.org"`, `"-bad.example.org"`, `"a.org", "A.org"`} {
		_, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nweb = true\nweb_domains = ["+bad+"]\n"))
		if CodeOf(err) != sdk.ErrorCodeInvalid || !strings.Contains(err.Error(), "第") {
			t.Errorf("web_domains = [%s] 要回白話的 Invalid（說第幾項）：%v", bad, err)
		}
	}
	// 寫了網站卻沒開上網：設定錯誤，白話說要開 web 或清空。
	_, err = LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\nweb_domains = [\"kids.example.org\"]\n"))
	if CodeOf(err) != sdk.ErrorCodeInvalid || !strings.Contains(err.Error(), "parental.web") {
		t.Errorf("web_domains 有值但 web = false 要回 Invalid：%v", err)
	}
	if h, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\n")); err != nil || h.Parental.Web {
		t.Fatalf("沒寫 web＝不能上網：%v %v", h, err)
	}
}

// evergenie config set parental.locked true／false 改得動（家長在那台電腦上鎖、解）。
func TestParentalLockSetByConfig(t *testing.T) {
	dir := cfgHomeDir(t)
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for _, v := range []string{"true", "false"} {
		if _, got, err := SetHomeValue(dir, "parental.locked", v, now); err != nil || got != v {
			t.Fatalf("config set parental.locked %s：%q %v", v, got, err)
		}
		h, err := LoadHome(dir)
		if err != nil {
			t.Fatal(err)
		}
		if h.Parental.Locked != (v == "true") {
			t.Fatalf("改成 %s 之後讀到 %v", v, h.Parental.Locked)
		}
		now = now.Add(time.Second)
	}
	if _, _, err := SetHomeValue(dir, "parental.web", `true`, now); err != nil {
		t.Fatalf("config set parental.web：%v", err)
	}
	now = now.Add(time.Second)
	if _, _, err := SetHomeValue(dir, "parental.web_domains", `["kids.example.org", "science.example.com"]`, now); err != nil {
		t.Fatalf("config set parental.web_domains：%v", err)
	}
	if h, err := LoadHome(dir); err != nil || len(h.Parental.WebDomains) != 2 {
		t.Fatalf("網站名單要寫進去：%v %v", h, err)
	}
	if _, _, err := SetHomeValue(dir, "parental.web_domains", `["https://kids.example.org"]`, now.Add(time.Second)); CodeOf(err) != sdk.ErrorCodeInvalid {
		t.Fatalf("寫錯的網址要被退回（還原成改之前）：%v", err)
	}
}

// 對話指令只有換模型、換思考力度算改設定；清掉、整理、停止不擋；解不開的內容一律擋。表外的方法不擋。
func TestParentalBlocksOnlySettingCommands(t *testing.T) {
	for body, want := range map[string]bool{
		`{"command":"model","arg":"x"}`:  true,
		`{"command":"effort","arg":"x"}`: true,
		`{"command":"clear"}`:            false,
		`{"command":"compact"}`:          false,
		`{"command":"interrupt"}`:        false,
		`not json`:                       true,
	} {
		if got := ParentalBlocks("session", "command", []byte(body)); got != want {
			t.Errorf("session.command %s：擋 = %v，要 %v", body, got, want)
		}
	}
	for _, sm := range []string{"session/chat", "reminders/create", "notify/set_prefs", "vault/put", "system/set_mode", "web/set_menu_prefs"} {
		svc, m, _ := strings.Cut(sm, "/")
		if ParentalBlocks(svc, m, []byte(`{}`)) {
			t.Errorf("%s 不該擋（孩子照常用）", sm)
		}
	}
	for _, sm := range []string{"agents/add_rule", "system/set_config", "rules/save", "policy/decide", "scheduler/save_job", "package/set_enabled", "personas/update", "system/set_permission_levels"} {
		svc, m, _ := strings.Cut(sm, "/")
		if !ParentalBlocks(svc, m, []byte(`{}`)) {
			t.Errorf("%s 要擋", sm)
		}
	}
}

// ParentalWatch 跟著 home.toml 改：鎖上、換稱呼不用重開；讀壞了沿用上一次（不會變成沒鎖）。
func TestParentalWatchFollowsHomeToml(t *testing.T) {
	dir := configDir(t, homeConfig+"\n[parental]\nlocked = true\n")
	var w ParentalWatch
	if p := w.Get(dir); !p.Locked || p.ManagerName() != "家長" {
		t.Fatalf("要讀到鎖上：%+v", p)
	}
	path := filepath.Join(dir, "home.toml")
	if err := os.WriteFile(path, []byte(homeConfig+"\n[parental]\nlocked = false\nmanager = \"媽媽\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := w.Get(dir); p.Locked || p.Manager != "媽媽" {
		t.Fatalf("改了要馬上讀到：%+v", p)
	}
	if err := os.WriteFile(path, []byte(homeConfig+"\n[parental]\nlocked = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !w.Get(dir).Locked {
		t.Fatal("鎖回去要馬上讀到")
	}
	if err := os.WriteFile(path, []byte("這不是 toml [[["), 0o600); err != nil {
		t.Fatal(err)
	}
	if !w.Get(dir).Locked {
		t.Fatal("設定讀壞了要沿用上一次（鎖著），不能變成沒鎖")
	}
	// [parental] 寫錯一項（網站沒開 web 卻寫了名單、稱呼太長）：照寫的 locked 算，其他用最嚴的。
	if err := os.WriteFile(path, []byte(homeConfig+"\n[parental]\nlocked = true\nmanager = \""+strings.Repeat("長", 30)+"\"\nweb_domains = [\"kids.example.org\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := (&ParentalWatch{}).Get(dir); !p.Locked || p.Web || len(p.WebDomains) > 0 || p.ManagerName() != "家長" {
		t.Fatalf("寫錯一項要照 locked 算、其他最嚴：%+v", p)
	}
	if (&ParentalWatch{}).Get("").Locked {
		t.Fatal("沒有家要回沒鎖")
	}
}

// manager_homes：完整路徑或 ~/ 開頭才收（DEV-182，給 app CLI-5 認家長的秘書）。
func TestParentalManagerHomesValidation(t *testing.T) {
	h, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\nmanager_homes = [\" ~/Workspace/me/home \", \"/Users/x/home\"]\n"))
	if err != nil || len(h.Parental.ManagerHomes) != 2 || h.Parental.ManagerHomes[0] != "~/Workspace/me/home" {
		t.Fatalf("合格的家長家要收下：%+v %v", h, err)
	}
	for _, bad := range []string{`["relative/home"]`, `[""]`} {
		if _, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nlocked = true\nmanager_homes = "+bad+"\n")); err == nil || !strings.Contains(err.Error(), "家長的家") {
			t.Fatalf("%s 要退回：%v", bad, err)
		}
	}
}

// manager_agents：職位 id 格式、不重複，而且要先寫 manager_homes；沒寫＝那些家的秘書都算（DEV-182，app CLI-5）。
func TestParentalManagerAgentsValidation(t *testing.T) {
	base := homeConfig + "\n[parental]\nlocked = true\nmanager_homes = [\"~/me\"]\n"
	h, err := LoadHome(configDir(t, base+"manager_agents = [\" life \", \"system\"]\n"))
	if err != nil || len(h.Parental.ManagerAgents) != 2 || h.Parental.ManagerAgents[0] != "life" {
		t.Fatalf("合格的職位要收下：%+v %v", h, err)
	}
	if !h.Parental.ManagerAgent("life") || h.Parental.ManagerAgent("art") {
		t.Fatal("寫了 manager_agents 只有列的職位算")
	}
	if !(Parental{}).ManagerAgent("art") {
		t.Fatal("沒寫 manager_agents 任何職位都算")
	}
	for _, bad := range []string{`["Life"]`, `["life", "life"]`, `[""]`, `["a b"]`} {
		if _, err := LoadHome(configDir(t, base+"manager_agents = "+bad+"\n")); err == nil || !strings.Contains(err.Error(), "算家長的職位") {
			t.Fatalf("%s 要退回：%v", bad, err)
		}
	}
	if _, err := LoadHome(configDir(t, homeConfig+"\n[parental]\nmanager_agents = [\"life\"]\n")); err == nil || !strings.Contains(err.Error(), "manager_homes") {
		t.Fatalf("沒寫家長的家卻寫了職位要退回：%v", err)
	}
}

// ParentalWatch 第一次就讀不到或讀不懂：當成鎖上（最嚴），不能變成沒鎖；之後讀到合格的才照寫的（DEV-182）。
func TestParentalWatchFirstFailureIsLocked(t *testing.T) {
	dir := t.TempDir()
	var w ParentalWatch
	if p := w.Get(dir); !p.Locked || p.Web || p.ManagerName() != "家長" {
		t.Fatalf("讀不到 home.toml 要當成鎖上：%+v", p)
	}
	path := filepath.Join(dir, "home.toml")
	if err := os.WriteFile(path, []byte("這不是 toml [[["), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := (&ParentalWatch{}).Get(dir); !p.Locked {
		t.Fatalf("第一次就讀不懂要當成鎖上：%+v", p)
	}
	if err := os.WriteFile(path, []byte(homeConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if w.Get(dir).Locked {
		t.Fatal("讀到沒寫 [parental] 的設定要是沒鎖")
	}
}

// 看板的清備份：只有 run=true（現在就清）算改設定，只看報告不擋；解不開一律擋（DEV-182）。
func TestParentalBlocksBackupSweepRunOnly(t *testing.T) {
	for body, want := range map[string]bool{`{"run":true}`: true, `{}`: false, `{"run":false}`: false, `not json`: true} {
		if got := ParentalBlocks("system", "backup_sweep", []byte(body)); got != want {
			t.Errorf("system.backup_sweep %s：擋 = %v，要 %v", body, got, want)
		}
	}
}
