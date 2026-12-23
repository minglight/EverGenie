# 上線程式 evergenie-ship：怎麼用、出事怎麼辦

Status: DRAFT — 2026-12-23（DEV-190），pending author review.

維護者自己發版用。做完的分支交給它，它合併、檢查、審查、上到自己的家、觀察，壞了自動退回；每週把私人正本推到公開的那份。給交件的秘書與要處理問題的人看。規則與理由在 admin 的說明卡（ADM-40～ADM-53）；部署工具本身看 [release.md](release.md)。

## 交件
1. 從正本 `live/main` 開分支，改好、commit。每一個 commit 的內容與訊息都會公開：私人的字只要出現過一次，後來刪掉也不行，要改寫那個 commit。
2. 改到畫面的先在開發家看過、截圖。
3. 交：
   ```
   evergenie-ship submit --task DEV-12 --branch <分支> --repo <分支所在的資料夾> --summary "一句話說改了什麼" [--shot <截圖>]
   ```
   `--summary` 會變成公開的 commit 訊息。交的是當下那個 commit，之後再改要重新交。
4. 看進度：`evergenie-ship status`（`--history` 連做完的、`--json` 給程式讀）。

結果用傳話告訴設定裡的職位。退回就照原因修好再交，是新的一件；同一張單退過 2 次，第三次要主人看。

## 等級
| 等級 | 例子 | 怎麼上 |
|---|---|---|
| 綠 | 畫面、文字、一般功能、修錯 | 自動；開發家觀察 10 分鐘 |
| 黃 | 對話、引擎、排程、收送話、共用規則；測試的期望值改了；退掉以前上過的件（那一件動過權限、資料格式這類的，退掉也是紅） | 自動；開發家觀察 30 分鐘 |
| 紅 | 登入與權限、管「誰可以做什麼」的檔與判斷（拿掉也算）、密鑰、遮私人字的程式、刪資料或改資料格式、花錢或對外發送、本來就會刪檔或跑外部程式的檔、檢查與部署工具、相依套件、全新的套件、測試變少、不是主人交代的、不在「可以自動」清單裡的地方 | 停在「等主人點頭」 |

**紅級現在要走人手流程**：程式還分不出看板上的按鈕是不是主人本人按的，所以按了不算數，通知也沒有「好」可以按。主人在對話裡答應之後，由秘書照 [release.md](release.md) 做（先等正在觀察的那件走完，不然它會因為正本被動過而停下來）；把那個 commit 原樣合進正本，那一件會自己收掉，之後 `undo` 也退得掉（改寫過再放進去的認不出來，要人手退）。主人按「不要上」就退回。

## 叫停、繼續、退掉
| 主人說 | 做什麼 |
|---|---|
| 先不要自動上線 | `evergenie-ship pause --reason "<原因>"`：交進來的只排隊；正在換的家會換完，不再換下一個；換過的照樣看著、壞了照樣退 |
| 可以繼續了 | `evergenie-ship resume`（同時有「等人處理」時一次只解一個，它會說還停著） |
| 退掉第 N 件 | `evergenie-ship undo N --reason "<一句話，會公開>"`：還沒上線的取消、正在觀察的馬上退（停著也退）、已經上完的插到還沒動到家的件前面走一遍（停著時要先解除） |
| 這件留在開發家就好 | `evergenie-ship keep N`：正在上的那一件到此為止，不上其他家 |

22:00～07:01 不重開任何家：晚上交的等早上，半夜發現壞了先通知、早上才退。

改 `ship.json` 的 `mode` 馬上算數，不用重開服務：寫進正本之前、換每一個家之前都會再看一次。改成 `check-only` 就不寫正本也不換家，改成 `workshop` 就不換其他家；已經換過的家照樣觀察、壞了照樣退。設定檔寫壞了會停下來，不照舊的做。其他欄位改了要重跑 `install`。

## 每週公開推送
星期一 10:00 自己做。推之前除了掃私人字，還把這次要推的整段（每個 commit 的訊息、最後的差異、中間出現過後來刪掉的內容）交給隱私審查看一次；同一段審過就不重審，多一個 commit 就整段重審。要自己先看會不會過：`evergenie-ship publish --dry-run`（也會問審查）。停下來時通知會寫原因：

| 原因 | 怎麼辦 |
|---|---|
| 某個 commit 裡有不能公開的字 | 已經在正本的歷史裡，不能直接改掉：停下來跟主人商量，不強推 |
| 隱私審查沒過、拿不準、問不到、看不完 | 照它說的檔或 commit 去看。真的有私人的字同上一列；看過沒問題而它一直拿不準、或一週的量太大看不完：跟主人說，答應了照「人手推」做 |
| 有程式看不出內容的新檔（圖片、二進位檔、包在文字裡的圖片） | 一個一個看過，問主人；答應了照 [public-release.md](public-release.md)「人手推」做。它不會自己放行，看到公開的那份跟上了就接著走 |
| 公開的那份有正本沒有的 commit | 有人直接推了公開的那份：先查是什麼，合進正本再推 |
| 還有正在上線的 | 不用管，同一天空下來會自己再試；過了當天才通知 |

## 停下來了（通知說「自動上線停下來了」）
先跑 `evergenie-ship status` 看停在哪一件、為什麼；完整輸出在 `~/.evergenie-release/ship/logs/<件號>-*.log`。處理好再 `evergenie-ship resume`，它會先查各家現在跑哪一版，再從停下的那一步接著做。停著時它不往前推，但照樣看著已經換過的家，壞了會自己退、再通知一次。

| 原因 | 先做什麼 |
|---|---|
| 換上新版沒過，而且換不回去；退不回上一版 | 最急：那個家可能跑不起來。照 release.md「退路」人手換回，家好了再 `resume`：它會把這一件退掉，不會再換同一版 |
| 要退回，但有的家退不好 | 通知列了哪些退了、哪些沒退與原因。連不到的把那台弄好就 `resume`；說程式資料夾的內容還在新版的，到那台的 repo 看 `git status`，收好別人的改動、`git reset --keep` 到原因裡寫的上線前那個 commit、重開那個家，再 `resume` |
| 換上去之後退不回來，先不上 | 還沒動那個家。照它寫的原因處理：上次更新整理過資料、看不出是哪一版的，查 `evergenie upgrade --status`，沒問題就請主人確認那次更新；程式資料夾不在 `main` 的，收好切回來；沒有 `bin/` 的，先人手部署一次。再 `resume` |
| 連線連續斷了 | 不是這一件的錯。先連得到那台，再 `scripts/deploy.sh --check-rollback <目標>` 與看那台跑哪一版；`resume` 之後它會先換回再重做 |
| 超過時限、那支還在跑 | 部署那支沒有被關掉（關到一半更糟）。看 log 最後在做什麼：還在動就等它，它做完、`resume` 後會接著走，不重做。確定卡死了才停掉那一支，看那個家跑哪一版，再 `resume`。這段時間之前換好的家照樣看著 |
| 一直有另一支部署工具在動 | 有人手動在跑 `scripts/deploy.sh`：等它做完再 `resume`。同一台電腦同時只能有一支，行程不在了鎖會自己解開 |
| 設定的 `repo` 可能寫錯 | 家換好了，但設定寫的程式資料夾不是這一版：改對 `homes` 的 `repo`，重跑 `evergenie-ship install`，再 `resume`（不會重做部署） |
| 看不懂 `ship.json` | 改好設定再 `resume` |
| 一直走不下去 | 不屬於哪一件，重開服務也會記得停著。看 `serve.log` 最後的錯誤（硬碟滿了、checkout 壞了），好了再 `resume` |
| 要守著的服務少了 | 照 release.md 看那台少了哪個服務，開回來再 `resume` |
| 還沒動就停了 | 看 log：多半是連不上、或部署用的資料夾有沒 commit 的改動 |
| 健康檢查本來就有要處理的 | 照 `evergenie doctor` 說的把那個家修好（除了資料寫壞、排程、對話卡住這三種，部署工具看到紅字就不會讓新版留下） |
| 複本推不到 | 看另一台連不連得上；還沒有動任何家 |
| 部署前就有問題、觀察到一半連不到 | 先把那個家或那台弄好；不是這一件的錯 |
| 可能是模型服務斷線 | 沒換版的家也不回話。等服務好了再 `resume` |
| 跑的不是這一件的版本 | 有人直接部署過。查清楚是誰、為什麼；要留現在跑的就 `keep` 再 `resume`；要退的話，那個家要先照 release.md 換回這一件的版本，再 `undo`、`resume` |
| 正本被別的東西動過 | 有人直接推了正本。看多了什麼：這一件留在已經上的家就好用 `keep`，不要了用 `undo`，再 `resume` |

看不懂、或兩次 `resume` 都停在同一個地方：不要一直試，跟主人說。

**不停、只在「上線了」的通知裡提醒的**：某個家有資料寫壞、排程要處理、有一個對話卡住。跟這一版無關，照 `evergenie doctor` 說的修就好。

**通知說「上線程式沒有在動了」**：`evergenie-ship status` 看最後心跳與有沒有在跑，`~/.evergenie-release/ship/logs/serve.log` 看它為什麼停；修好後重跑 `evergenie-ship install` 會重新開服務。這段時間已經換上去的家沒有人看著。

## 安裝與設定
```
make build
bin/evergenie-ship install --root <暫存資料夾>   # 先試跑：只放檔案，不開服務
bin/evergenie-ship install                       # 放到 ~/.evergenie-release/ship/bin/，開 launchd 服務 com.evergenie.ship
```
第一次會寫一份 `~/.evergenie-release/ship.json`，模式是只檢查、不上線。跑的是複本，repo 換版不影響它；這支自己改了要再 `install` 一次。服務的 PATH 是安裝當下的，要找得到 `git`、`go`、`node`、`claude`。

設定的欄位見 `packages/official/admin/internal/ship/config.go` → `Config`，沒寫的用預設。要填的：

| 欄位 | 寫什麼 |
|---|---|
| `mode` | `check-only`（只檢查）→ `workshop`（只上開發家）→ `all`。`status` 會說連續幾件沒退版；跟執行中的那支不一樣時也會說 |
| `checkout` | 這支專用的 clone，`origin` 指到私人正本；沒有別人用 |
| `mirror`、`public` | 另一台複本、公開那份的 git 網址 |
| `homes` | 照上線順序；第一個是先上去觀察的。**四個家都要列**（開發家、mini、跟著 mini 的開發家、office），就算模式只上開發家：退件比對、模型斷線時問別的家、通知的備援都靠它們，只寫一個 `status` 會警告。開發家的 `repo` 一定要明寫：它跑專用的 checkout，跟部署工具的預設不同。`target` 只能是 `workshop`、`mini`、`mini-dev`、`office`；`repo` 是那個家的程式資料夾，跟部署工具的預設不同才寫；跟著 mini 換的開發家寫 `"follows": "mini"`；別台的要寫 `host`、`socket`、`board_url`（從那台自己看的網址）；`agent` 是試一句話的職位 |
| `notify` | 通知送到哪個家、哪個職位；任務單也查這個家。送不到時依序改送 `fallback` 列的家 |
| `review.engine_config`、`review.model` | 審查用的帳號設定（原樣交給引擎）與模型 |

正本與複本是 bare repo，`update` hook 只讓帶 `EVERGENIE_SHIP_LAND=1` 的推 main；這支推的時候會自己帶。

## 切換（從人手部署換成交件）
每一步都好了才做下一步；第 5 步之前隨時可以停在那裡，照舊人手部署。
1. 四個家都查 `evergenie upgrade --status`（用那個家的 `EVERGENIE_HOME`），再各跑一次 `scripts/deploy.sh --check-rollback <目標>`：上次更新有沒確認的先請主人確認。
2. 把上線程式併進 main（不含「切換後的規則文件」），照舊流程人手部署一次：之後的部署工具與每個家的看家程式才是新的。
3. 建好私人正本與另一台的複本（bare repo，都有 `update` hook），clone 一份 `checkout`。**先寫好 `ship.json`**（`check-only`、四個家），再 `evergenie-ship install`；`status` 要看得到心跳、沒有警告。
4. 交一件小的：要走到「檢查過了」就停，正本與每個家都沒動。
5. `evergenie-ship pause --reason "切換"`，把五個 checkout 的 `origin` 改指私人正本：這台的部署用、開發家用、上線程式用三份，另一台的部署用、開發家用兩份（那兩份指複本）。各跑 `git fetch` 確認 `origin/main` 一樣。開發用的主資料夾不改，另外加 remote `live`。
6. 併「切換後的規則文件」；從這裡開始大家改用交件。
7. `mode` 改成 `workshop`，`resume`。交一件綠級的看它走完，再交一件、在觀察時 `undo`，確認開發家與正本都回到原樣。
8. 連續幾件都沒事，問過主人再改成 `all`。

## 還原（不用它了）
1. `evergenie-ship status` 沒有正在上線或觀察的；有就等它走完或 `undo`。
2. `evergenie-ship pause --reason "還原"`，再停服務（下一段）。
3. 把「切換後的規則文件」從正本撤掉。
4. 讓公開的那份跟上正本：照 [public-release.md](public-release.md)「人手推」。**跟上之前不要把 `origin` 改回公開的那份**：部署工具只退得回 `origin` 有的 commit，`origin` 比家裡跑的舊時，壞了會退不了內容。
5. 五個 checkout 的 `origin` 改回公開的那份，`git fetch` 後各跑一次 `scripts/deploy.sh --check-rollback <目標>`。之後照 [release.md](release.md) 人手部署。

## 停掉服務
只是先不要上線用 `pause` 就好。真的要停：
```
launchctl bootout gui/$(id -u)/com.evergenie.ship
mv ~/Library/LaunchAgents/com.evergenie.ship.plist ~/.evergenie-release/ship/   # 不搬走的話，下次登入又會開起來
```
停著的時候沒有人看著剛換上去的家，所以先確認沒有正在觀察的；開發家約 10 分鐘後會通知「沒有在動了」一次，是正常的。要再開就重跑 `evergenie-ship install`。

## 演習
`packages/official/admin/internal/ship/drill_test.go`：七件壞的、兩件好的，`go test ./internal/ship -run TestDrill` 隨時可以重跑；用真的審查跑的開關寫在檔頭。改了分級、檢查或審查的規則之後跑一次。
