// internal/feature/system/gitbackup — 說明卡 ai_docs/modules/system.md（system/gitbackup，GBK-n）。

// Package gitbackup 是家的 git 備份（DEV-175，法律第 7 條 2026-12-15 版）：家裡的文字（筆記、設定、角色卡、自己的套件）一個 repo，
// 照片影片聲音一個 repo，git 的資料放狀態資料夾、工作目錄就是家資料夾（不讀寫家裡本來的 .git、不吃家裡的 .gitignore）。
// 每小時看一次、有變才記；文字那個可以推到主人自己的私人遠端，照片影片永遠不推；照片的舊紀錄每月估一次能省多少，主人按了才清。
// 範圍跟整個家的備份一樣（同塊 homebackup 的 ScopePaths）；放在自己的子套件，因為它有自己的定時工作、健檢、指令與看板的一組。
package gitbackup
