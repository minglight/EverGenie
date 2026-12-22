package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// DEV-88：資料指令的 --home 從參數裡拿掉並換成絕對路徑；serve／init／service／tailscale 自己處理，不動。
func TestExtractHomeFlag(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "h")
	cases := []struct {
		args []string
		home string
		rest []string
		bad  bool
	}{
		{[]string{"roster"}, "", []string{"roster"}, false},
		{[]string{"roster", "--home", abs}, abs, []string{"roster"}, false},
		{[]string{"--home=" + abs, "tasks", "list", "--status", "open"}, abs, []string{"tasks", "list", "--status", "open"}, false},
		{[]string{"tasks", "add", "--home", abs, "標題"}, abs, []string{"tasks", "add", "標題"}, false},
		{[]string{"init", "--home", abs}, "", []string{"init", "--home", abs}, false},
		{[]string{"serve", "--home", abs}, "", []string{"serve", "--home", abs}, false},
		{[]string{"service", "status", "--home", abs}, "", []string{"service", "status", "--home", abs}, false},
		{[]string{"roster", "--home"}, "", nil, true},
		{[]string{"roster", "--home", "--json"}, "", nil, true},
		{[]string{"roster", "--home="}, "", nil, true},
	}
	for _, c := range cases {
		home, rest, err := extractHomeFlag(c.args)
		if (err != nil) != c.bad {
			t.Fatalf("%v：err=%v", c.args, err)
		}
		if c.bad {
			continue
		}
		if home != c.home || !reflect.DeepEqual(rest, c.rest) {
			t.Fatalf("%v：home=%q rest=%v，想要 %q %v", c.args, home, rest, c.home, c.rest)
		}
	}
}

func TestUseHomeFlagSetsEnv(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "h")
	got := ""
	rest, err := useHomeFlag([]string{"roster", "--home", abs}, func(k, v string) error {
		if k != "EVERGENIE_HOME" {
			t.Fatal(k)
		}
		got = v
		return nil
	})
	if err != nil || got != abs || !reflect.DeepEqual(rest, []string{"roster"}) {
		t.Fatal(got, rest, err)
	}
}

// DEV-182（app CLI-5）：家長鎖上的對話寫了 --home（任何位置、--home= 也算、自己處理 --home 的指令也算）一律回錯，不換家。
func TestUseHomeFlagRefusedWhenParentalLocked(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "h")
	t.Setenv("EVERGENIE_PARENTAL_LOCKED", "1")
	for _, args := range [][]string{
		{"say", "--home", abs, "life", "你好"},
		{"memory", "write", "--home=" + abs},
		{"doctor", "--home", abs},
		{"service", "status", "--home", abs},
	} {
		_, err := useHomeFlag(args, func(k, v string) error { t.Fatalf("不能換家：%s=%s", k, v); return nil })
		if err == nil || !strings.Contains(err.Error(), "家長鎖") {
			t.Fatalf("%v 要回錯：%v", args, err)
		}
	}
	rest, err := useHomeFlag([]string{"roster"}, func(string, string) error { return nil })
	if err != nil || !reflect.DeepEqual(rest, []string{"roster"}) {
		t.Fatalf("沒寫 --home 照常：%v %v", rest, err)
	}
}

func TestOtherHomeNoteHasLabelOrPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "沒有這個家")
	if got := otherHomeNote(missing); !strings.Contains(got, missing) || !strings.Contains(got, "另一個家") {
		t.Fatal(got)
	}
}
