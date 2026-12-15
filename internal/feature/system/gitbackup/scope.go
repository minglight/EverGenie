package gitbackup

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/minglight/evergenie/internal/base/engine/registry"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/feature/system/homebackup"
	"github.com/minglight/evergenie/sdk"
)

// mediaExts：照片、影片、聲音的副檔名（不分大小寫），進照片影片那個 repo（GBK-2）。
var mediaExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".heic": true, ".avif": true, ".bmp": true,
	".tif": true, ".tiff": true, ".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".mkv": true,
	".mp3": true, ".m4a": true, ".wav": true, ".aac": true, ".flac": true, ".ogg": true,
}

// 文字那個 repo 的限制（GBK-8、9）。
const (
	textMaxFile = 50 << 20 // 一個檔超過 50 MiB 不放進文字的 repo（遠端多半不收，一個大檔會讓之後每次都推不上去）
	keyScanMax  = 1 << 20  // 比 1 MB 小的才看內容有沒有私鑰（私鑰檔都很小）
	examplesMax = 5        // 現況裡列前幾個路徑
)

// secretNames：檔名（不分大小寫）像密碼、金鑰的一律不收（GBK-8）。只看檔名，不看在哪一層。
var secretNames = []string{
	".env", ".env.*", "*.env", "*.pem", "*.key", "*.p12", "*.pfx", "*.keystore", "*.jks", "*.ppk", "*.ovpn",
	"id_rsa*", "id_ed25519*", "id_ecdsa*", "id_dsa*", ".npmrc", ".netrc", ".pypirc", ".pgpass", ".git-credentials",
	"credentials", "credentials*.json", "*.kdbx", ".htpasswd",
}

// secretName 比兩個名字：原檔名，以及附件去掉上傳前綴後的名字（platform.ShareOriginalName：看板上傳、evergenie share
// 的檔名前面都加了前綴，例「20261215-101010-ab01-.env」）。
func secretName(name string) bool {
	for _, n := range []string{name, platform.ShareOriginalName(name)} {
		low := strings.ToLower(n)
		for _, p := range secretNames {
			if ok, _ := path.Match(p, low); ok {
				return true
			}
		}
	}
	return false
}

// privateKey 是私鑰檔開頭那一行（-----BEGIN … PRIVATE KEY-----，PGP 的多一個 BLOCK）。
var privateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----`)

// file 是要備份的一個檔：rel 是相對於家的路徑（斜線分隔），size 拿來分批。
type file struct {
	rel  string
	size int64
}

// scope 是這個家這一次要收的檔，分成兩個 repo；沒收的照原因記下來（進日誌與現況）。
type scope struct {
	text, media []file
	// 讀不到的檔與資料夾（權限、系統的隱私保護），照它會進哪個 repo 分開記
	unreadableText, unreadableMedia []string
	secretLike                      []string // 檔名或內容看起來像密碼、金鑰的（GBK-8）
	tooBig                          []string // 超過 textMaxFile、沒放進文字 repo 的（GBK-9）
	shareErr                        error    // vault 沒讀完，這次附件一個都沒收（GBK-10）
}

// readable：這個檔現在打得開（git 讀不到一個檔，整批都會失敗）。
func readable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func (s scope) unreadable(kind string) []string {
	if kind == sdk.BackupGitMedia {
		return s.unreadableMedia
	}
	return s.unreadableText
}

func (s scope) of(kind string) []file {
	if kind == sdk.BackupGitMedia {
		return s.media
	}
	return s.text
}

// skipName：不管在哪一層都不收的名字：舊的複本（.bak-）、版本控制資料夾、AI 程式的工作資料夾、套件的下載資料夾、
// 系統長出來的檔、寫到一半的暫存檔。
func skipName(name string) bool {
	return strings.Contains(name, ".bak-") || strings.EqualFold(name, ".git") || name == "node_modules" || name == ".DS_Store" ||
		strings.HasPrefix(name, ".atomic-") || slices.Contains(registry.WorkDirNames(), name)
}

// isMedia：照片影片那個 repo 收的：附件與圖庫資料夾底下的全部，加上副檔名是圖、影片、聲音的。分法只看路徑，同一個檔每次都進同一個 repo。
func isMedia(rel, mediaRoot string) bool {
	if mediaRoot != "" && (rel == mediaRoot || strings.HasPrefix(rel, mediaRoot+"/")) {
		return true
	}
	return mediaExts[strings.ToLower(filepath.Ext(rel))]
}

// collect 走一遍這個家要備份的範圍（跟整個家的備份同一個範圍，homebackup.ScopePaths），排掉一律不收的，照分法分兩堆。
// 一律不收：秘密檔、檔名像密碼金鑰的（secretNames）、狀態資料夾、runtime/、生圖過程稿（media/art/runs/）、skipName 的、
// 還原的工作資料夾、符號連結與其他不是一般檔的東西。附件暫存（media/share/）只收 vault 有引用的（GBK-10）。
// checkText：要給文字 repo 用（看內容有沒有私鑰、擋太大的檔）；照片影片那一輪不讀文字檔的內容。
func collect(home string, checkText bool) (scope, error) {
	home = filepath.Clean(home)
	h, err := platform.LoadHome(home)
	if err != nil {
		return scope{}, err
	}
	l := h.Paths()
	sharesDir := l.Shares()
	var never []string // 絕對路徑：本身與底下都不收
	if l.V2 {
		never = append(never, l.State)
	}
	never = append(never, l.Secrets(), sharesDir, l.Media("art", "runs"), platform.GitBackupDir(home), filepath.Join(home, ".restore"))
	if sp := h.SecretsPath(); sp != "" {
		never = append(never, sp)
	}
	runtimeDir, artDir := l.Runtime(), l.Media("art")
	mediaRoot := ""
	if rel, err := filepath.Rel(home, l.Media()); err == nil && !strings.HasPrefix(rel, "..") {
		mediaRoot = filepath.ToSlash(rel)
	}
	if !l.V2 {
		mediaRoot = filepath.ToSlash(filepath.Join("runtime", "art")) // 第 1 版的 media 就是 runtime/，只有 art/ 是主人的
	}
	under := func(path, dir string) bool {
		return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
	}
	excluded := func(path string) bool {
		for _, n := range never {
			if under(path, n) {
				return true
			}
		}
		// runtime/ 是暫存；第 1 版的圖庫在 runtime/art/，那裡照收
		return under(path, runtimeDir) && !(!l.V2 && under(path, artDir))
	}
	relOf := func(path string) (string, bool) {
		rel, err := filepath.Rel(home, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return "", false
		}
		return filepath.ToSlash(rel), true
	}
	var out scope
	cantRead := func(rel string, media bool) {
		if media {
			out.unreadableMedia = append(out.unreadableMedia, rel)
		} else {
			out.unreadableText = append(out.unreadableText, rel)
		}
	}
	seen := map[string]bool{}
	// take 決定一個一般檔進哪個 repo、還是不收。share：附件資料夾的檔只看副檔名分（GBK-10）。
	take := func(path string, d fs.DirEntry, share bool) {
		rel, ok := relOf(path)
		if !ok || seen[rel] {
			return
		}
		seen[rel] = true
		media := mediaExts[strings.ToLower(filepath.Ext(rel))] || (!share && isMedia(rel, mediaRoot))
		if secretName(d.Name()) {
			out.secretLike = append(out.secretLike, rel)
			return
		}
		fi, err := d.Info()
		if err != nil {
			return // 剛被刪掉
		}
		// 附件（不管進哪個 repo）一律看內容：上傳的檔改個名字、加個前綴就能繞過檔名規則（GBK-8）
		if share && fi.Size() < keyScanMax {
			data, err := os.ReadFile(path)
			if err != nil {
				cantRead(rel, media)
				return
			}
			if privateKey.Match(data) {
				out.secretLike = append(out.secretLike, rel)
				return
			}
		}
		if media {
			if !readable(path) {
				cantRead(rel, true) // 讀不到的檔跳過，不讓整批失敗
				return
			}
			out.media = append(out.media, file{rel: rel, size: fi.Size()})
			return
		}
		if checkText {
			if fi.Size() > textMaxFile {
				out.tooBig = append(out.tooBig, rel)
				return
			}
			if fi.Size() < keyScanMax {
				data, err := os.ReadFile(path)
				if err != nil {
					cantRead(rel, false)
					return
				}
				if privateKey.Match(data) {
					out.secretLike = append(out.secretLike, rel)
					return
				}
			} else if !readable(path) {
				cantRead(rel, false)
				return
			}
		} else if !readable(path) {
			cantRead(rel, false)
			return
		}
		out.text = append(out.text, file{rel: rel, size: fi.Size()})
	}
	for _, root := range homebackup.ScopePaths(home) {
		root = filepath.Clean(root)
		if _, ok := relOf(root); !ok {
			continue // 家外面的不收（git 的工作目錄是家）
		}
		info, err := os.Lstat(root)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue // 不存在、整類是符號連結
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if excluded(path) || (path != home && d != nil && skipName(d.Name())) {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				// 讀不到的資料夾（權限）：跳過它、記下來，其他照收（GBK-2）
				if rel, ok := relOf(path); ok {
					cantRead(rel, isMedia(rel, mediaRoot))
				}
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			take(path, d, false)
			return nil
		})
		if err != nil {
			return scope{}, err
		}
	}
	// 附件資料夾最上層、vault 有引用的一般檔（跟 HBK-13 的清理用同一份引用清單）
	if entries, err := os.ReadDir(sharesDir); err == nil {
		var names []string
		byName := map[string]fs.DirEntry{}
		for _, e := range entries {
			if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || skipName(e.Name()) {
				continue
			}
			names = append(names, e.Name())
			byName[e.Name()] = e
		}
		if len(names) > 0 {
			used, err := homebackup.SharesUsedInVault(home, names)
			if err != nil {
				out.shareErr = err
			}
			for _, n := range names {
				if used[n] {
					take(filepath.Join(sharesDir, n), byName[n], true)
				}
			}
		}
	}
	for _, list := range []*[]file{&out.text, &out.media} {
		sort.Slice(*list, func(i, j int) bool { return (*list)[i].rel < (*list)[j].rel })
	}
	for _, list := range []*[]string{&out.unreadableText, &out.unreadableMedia, &out.secretLike, &out.tooBig} {
		sort.Strings(*list)
	}
	return out, nil
}
