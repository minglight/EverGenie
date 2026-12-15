package registry

// WorkDirNames 是 AI 程式在它工作的資料夾裡自己放的工作資料夾名字（設定、工作複本、暫存）。
// 家的備份（更新前的備份、整個家的備份、git 備份）都不收這些：不是主人的資料，又可能很大（DEV-175，真機一份舊工作複本 268M）。
// 核心其他地方不寫平台名稱（MOD-N7），集中在這裡；只有資料，沒有行為分支。
func WorkDirNames() []string {
	return []string{".claude", ".codex"}
}
