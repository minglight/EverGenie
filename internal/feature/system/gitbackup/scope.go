package gitbackup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

// file 是要備份的一個檔：rel 是相對於家的路徑（斜線分隔），size 拿來分批。
type file struct {
	rel  string
	size int64
}

// scope 是這個家這一次要收的檔，分成兩個 repo。
type scope struct {
	text, media []file
	unreadable  []string // 讀不到、這次沒收的檔（只進日誌）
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
// 一律不收：秘密檔、狀態資料夾、runtime/、附件暫存（media/share/）、生圖過程稿（media/art/runs/）、skipName 的、還原的工作資料夾、
// 符號連結與其他不是一般檔的東西。
func collect(home string) (scope, error) {
	home = filepath.Clean(home)
	h, err := platform.LoadHome(home)
	if err != nil {
		return scope{}, err
	}
	l := h.Paths()
	var never []string // 絕對路徑：本身與底下都不收
	if l.V2 {
		never = append(never, l.State)
	}
	never = append(never, l.Secrets(), l.Shares(), l.Media("art", "runs"), platform.GitBackupDir(home), filepath.Join(home, ".restore"))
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
	var out scope
	seen := map[string]bool{}
	for _, root := range homebackup.ScopePaths(home) {
		root = filepath.Clean(root)
		if rel, err := filepath.Rel(home, root); err != nil || strings.HasPrefix(rel, "..") {
			continue // 家外面的不收（git 的工作目錄是家）
		}
		info, err := os.Lstat(root)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue // 不存在、整類是符號連結
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if excluded(path) || (path != home && skipName(d.Name())) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(home, path)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if seen[rel] {
				return nil
			}
			seen[rel] = true
			fi, err := d.Info()
			if err != nil {
				return nil // 剛被刪掉
			}
			if !readable(path) {
				out.unreadable = append(out.unreadable, rel) // 讀不到的檔（權限、系統的隱私保護）跳過，不讓整批失敗
				return nil
			}
			f := file{rel: rel, size: fi.Size()}
			if isMedia(rel, mediaRoot) {
				out.media = append(out.media, f)
			} else {
				out.text = append(out.text, f)
			}
			return nil
		})
		if err != nil {
			return scope{}, err
		}
	}
	sort.Slice(out.text, func(i, j int) bool { return out.text[i].rel < out.text[j].rel })
	sort.Slice(out.media, func(i, j int) bool { return out.media[i].rel < out.media[j].rel })
	return out, nil
}
