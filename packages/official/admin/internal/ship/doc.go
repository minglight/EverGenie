// Package ship 是上線程式 evergenie-ship 的內容（說明卡 admin 的「自動上線」、維運手冊 ship.md；DEV-190）：
// 做完的分支交進來之後，一件一件合併、檢查、審查、上線、觀察，壞了自動退回；另外每週把私人正本快轉推到公開的那份。
//
// 只給發行者的開發機用，不隨任何一個家啟動，也不進發行檔。只 import 標準庫、sdk 與同模組的 internal/run。
//
// 檔案怎麼分：config.go 設定；store.go 隊伍（一件一個 JSON）；job.go 殺不死的子行程；git.go 合併與退回；scan.go 私人字檢查；
// grade.go 分級；review.go 三位審查；owner.go 主人的同意；health.go 看各家的狀況；deploy.go 部署與退回；machine.go 一件的流程；
// publish.go 每週公開推送；notify.go 通知；install.go 安裝；cli.go 指令。
package ship
