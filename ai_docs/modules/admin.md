# 模組：admin（官方選用套件 `packages/official/admin`）
Status: DRAFT — 設計 2026-10-23（P0-S7，簡版），pending author review.

**目的：** 官方發行者的工具：發版、官方內容製作、相容檢查、深度除錯。判斷規則是「拿掉它，使用者的家照樣完整運作」（D-12）。
**種類：** 官方選用套件（附程式＋看板頁面；開發 EverGenie 的家才啟用。2026-10-31 起 `/admin/` 網站、DEV 單、`dev` 服務、發行者旗標都拿掉，計畫 `2026-10-31-dev-workshop-split`）

## MUST
- **ADM-1** — 發版（nightly／safe／release）、版號、release notes。
- **ADM-2** — 官方內容製作：角色、衣服（設計中的草稿）、圖庫、生圖技能、出角色包。
- **ADM-3** — 廢除（2026-10-31 工坊拆分）：`/admin/` 網站拿掉；admin 只剩看板裡的兩個套件頁面（ADM-27）。
- **ADM-4** — 隱藏版不進角色包（角色包只收 `[admin] public_personas`，PRS-4）。
- **ADM-5** — 發版前的相容檢查：fixture 家跑新核心，官方套件都要通過新協定。
- **ADM-6** — 深度除錯頁：原始佇列、引擎事件 log、分身連線；一般使用者只在設定看簡單的健康狀態。
- **ADM-7** — 廢除（2026-10-31 工坊拆分）：`/admin/` 的外殼與導覽拿掉；開發用的家直接用看板。
- **ADM-8** — 廢除（2026-11-01，法律第 7 條：每台一個家、兩家不連線；restructure-s10）：開發家只看同一台，`[admin] dev_site` 不再讀（舊的 home.toml 留著也沒作用），`admin.devhome` 沒有 `site` 欄位、`state` 沒有 `offline`，「開發家」頁不列「在哪台」。舊的 `admin.devhome` 帶 `offline`／`site` 時頁面當沒設定，程式下一輪就蓋掉。
- **ADM-9** — 部署工具（發版流程缺口 4、D-35；`scripts/deploy.sh`，用法見 `runbooks/release.md` 步驟 5、6）：`<mini|office|all>`（在 office 跑，mini 先、office 後）遠端 `git fetch`＋`merge --ff-only origin/main` → 舊 `bin/` 留成 `bin.prev/` → `make build` → `evergenie service restart` → 檢查（doctor 沒有紅字且核心版本＝這次的 `git describe`、看板首頁 200 且 bundle 跟 dist 一致、`packages list` 有套件且沒有載入失敗的，停用中的套件帶著原因不算；三項一起重試到全過，最多 `EVERGENIE_DEPLOY_TRIES` 秒，免得重開時舊程式還在回應而誤判）→ 成功記下 `bin/.deployed-version`。已是最新版不重做（不蓋 `bin.prev/`）；repo 有沒提交的改動、不能快轉就不動 `bin/`；`all` 在 mini 沒過時不碰 office；`--dry-run` 只印指令、不 ssh、不執行。
- **ADM-10** — 部署的退路：編譯失敗、重開失敗或檢查沒過，自動把 `bin.prev/` 換回 `bin/`（壞的留 `bin.failed/`）、repo 的內容退回那一版的 commit、重開服務、印白話原因、結束碼 1，換不回去結束碼 3；`--rollback <機器>` 手動換回並再檢查一次。repo 的內容要一起退，因為家直接讀 repo 裡的官方套件，只換回執行檔的話壞的套件還在用：留 `bin.prev/` 時把執行檔那一版的 commit 記進 `bin.prev/.commit`，換回後 `main` 用 `git reset --keep` 退到它（不離開 `main`，下次照樣快轉）。不蓋掉沒 commit 的改動，也只退 origin 已經有的 commit；退不動時舊的執行檔照樣重開，但算換不回去（3）。舊的 `bin.prev/` 沒記 commit 就只換回執行檔，並說 repo 的內容還在新版。驗收 `scripts/deploy-test.sh`（`make deploy-test`，第 22 段是退內容；假的 ssh／evergenie／make／curl，不碰真的機器）；沒有會真的部署的 make 目標。
- **ADM-11** — 廢除（2026-10-31 工坊拆分）：`/admin/` 的聊天拿掉；看板的聊天本來就有切電腦的分頁。
- **ADM-12** — 廢除（2026-10-31 工坊拆分）：`dev.set_account` 拿掉；開發用帳號就是 admin 秘書的帳號，在看板「設定 → 秘書」改（通用設定，不另做 API）。
- **ADM-13** — 廢除（2026-10-31 工坊拆分）：DEV 單拿掉；開發任務是開發用的家（工坊家）的一般任務單，驗收照一般任務單。
- **ADM-14** — 廢除（2026-10-31 工坊拆分）：DEV 單拿掉；一般任務單的頁面照看板的做法。
- **ADM-15** — 開發家連結：`admin.devhome` 有 `url`（開發家 `home.toml [runtime] url`，只收 http／https）時「開發家」頁多一列「網址」（新分頁開）。
- **ADM-16** — 廢除（2026-10-31 工坊拆分）：DEV 單的表單拿掉。
- **ADM-17** — 廢除（2026-10-31 工坊拆分）：`/admin/` 網站拿掉。
- **ADM-18** — 廢除（2026-10-31 工坊拆分）：`/admin/` 的秘書頁拿掉；用看板的秘書頁。
- **ADM-19** — 廢除（2026-10-31 工坊拆分）：`/admin/` 的除錯頁拿掉；電腦、健康檢查在看板的設定頁。
- **ADM-20** — 廢除（2026-10-31 工坊拆分）：DEV 清單、單頁、總覽拿掉；用看板的任務單。
- **ADM-21** — 發版頁（ADM-27 的「發版」）：版本卡（`admin.release`：這台跑的版本〔`version`；跨台時代的舊資料只有 `sites` 時取第一個有版本的那台〕；main 最新；`detail` 有值時顯示）、還沒部署的改動（`pending_more` 時「還有更多」）、「部署到 mini 和 office」按鈕（有改動沒部署才出現）——先在畫面內確認，再開一張一般任務單給 admin 秘書（`agent = admin`，開工方式見 ADM-27；標題「部署 <short> 到 mini、office」，內文含版本與每個 pending commit）；admin 秘書已有沒結束、標題同開頭的單時換成連到那張。
- **ADM-22** — 正式發版工具（P8 第二輪 S1，REQ-277、REQ-278、REQ-132）：版號從 git tag 來（`scripts/version.sh`＝`git describe --tags --match 'v[0-9]*' --always --dirty` 去掉開頭的 `v`；`make build` 與 `scripts/deploy.sh` 都叫它，safe tag 不算版號）。`scripts/release.sh nightly|prepare|stable|status`：nightly 全新 clone `origin/main`、依 `EVERGENIE_RELEASE_STEPS` 跑全部測試，全過才在發行 repo 打 annotated `safe/<YYYY-MM-DD>`（同一天第二個 `.2`），同一個 commit 測過就不重跑（`--force` 例外）；prepare 依最新 safe 之後的 commit 建議版號（沒有上一個正式版 `0.1.0`、有 `feat` 就 minor+1、否則 patch+1，major 不自動動）並寫發版說明草稿；stable 把最新 safe 升格成 `vX.Y.Z`（版號要比上一版大、tag 還沒有、safe 的 commit 在 `origin/main` 上；不加 commit、不改檔案，tag 說明＝發版說明）；`--push` 才推 tag、`--dry-run` 什麼都不做。`dev.release` 多回上一個正式版、最新 safe、上次每晚測試、下一版草稿（讀 `[admin] release_state`，預設 `~/.evergenie-release`）。維護者自己的家照舊用 `scripts/deploy.sh` 部署 main（`runbooks/release.md`）。
- **ADM-23** — 發版頁的「正式版」區：上一個正式版、最新測試過的版本（和上一個正式版同 commit 寫「同一版」）、上次每晚測試（沒過的步驟紅字）；「跑發版測試」開「發版測試（每晚測試）」的任務單；有比上一個正式版新的測試過版本與 `next` 草稿時顯示版號（x.y.z 而且比上一版大）與發版說明（不能空）的表單，確認後開「發正式版 x.y.z」的任務單（內文含版號、測試過的版本與說明全文）。都開給 admin 秘書並開工（ADM-27），同一種沒結束的單已經有了就連到那張。
- **ADM-24** — 相容檢查與發版整套測試（P8 第二輪 S5，REQ-284、REQ-285、REQ-136）：`make compat`（`scripts/compat.sh`，先 `make build`）——sdk 的 `api.golden` 對上一個正式版只加不刪（沒有正式版 tag 就跳過並說明）、fixture 家與「上一個正式版建的家＋這一版 `migrate-home`」都要 serve 得起來（doctor 無紅字、官方套件全部載入）；`make release-e2e`（`scripts/release-e2e.sh`）——暫存資料夾、真的 git／`make build`／`serve`（`EVERGENIE_SERVICE_MODE=process`），依序走：建角色包、假 origin 三個 tag（`v0.0.3` 編得過但 `serve` 一進來就 `os.Exit(3)`）、一鍵安裝、檢查新版、升到指定版、壞版自動換回、手動退回、角色包沒網路與不退版、套件從網址裝與更新、`nightly`／`prepare`／`stable`（不推）、`make compat`、看板用的 `system.update_check`／`update_apply`；每段印 ✔／✘ 與秒數，沒過停在那一段、結束 1；暫存資料夾要短（unix socket 路徑上限），結束一定收掉起的 serve，不碰 launchd、tmux、正式家、不推任何東西。兩者都不隨 `make ci` 跑（`TestCompatAndReleaseE2EScriptsUsage`、`TestCompatScriptSDKAdditiveOnly` 只檢查語法、`--help` 與 sdk 比對邏輯），發版前與每晚測試的 `EVERGENIE_RELEASE_STEPS` 預設包含。2026-11-13 起（DEV-155）`make release-e2e` 接著跑下載版的 `dist-test`、`upgrade-download-test`、`install-test`、`clean-install-test` 與 `package-go-test`（最後這支**要網路**：真的從 go.dev 下載 Go 一次，packages PKG-66）。

- **ADM-25** — admin 官方套件（計畫 `2026-10-31-admin-out-of-core` A4／S4，2026-10-31 併進 計畫 `2026-10-31-dev-workshop-split`；`packages/official/admin`）：附程式（`kind = "program"`、`optional = true`，預設不啟用），程式只 import `sdk`。資料種類 `admin.release`（`ids = given`，只用 `current`：本機版本 `version`（2026-11-01 取代跨台時代每台一列的 `sites`，法律第 7 條；舊資料帶 `sites` 照樣讀，下一輪整筆換掉）、`main`、`pending`／`pending_more`、`latest`、`safe`、`nightly`、`next`、`detail`、`computed_at`，其餘形狀同舊的 `dev.release`）、`admin.devhome`（`ids = given`，只用 `current`：`state` unset／stopped／running、`path`、`version`、`board_port`、`detail`、`url`、`computed_at`，同舊的 `dev.status` 的 `home`）、`admin.request`（`ids = seq`、`R-`：`type = refresh`、`target` all／release／devhome、`state` pending → done／rejected）。
- **ADM-26** — admin 程式什麼時候算、算什麼：開機先處理積著的請求再算一輪，之後每 5 分鐘算一輪（git fetch 最多這麼頻繁，fetch 時限 15 秒、其他 git 10 秒）並封存處理完超過 7 天的請求；`admin.request` 有變就去抖 1 秒、合併 pending 請求的 `target` 算一次，寫好資料後才把請求標 done，看不懂的 `type` 標 rejected 並寫 `reason`。設定讀家的 `home.toml [admin]`（`repo`、`release_state`、`dev_home`；路徑 `~` 展開；讀不到用預設）。發版狀態算這台；開發家只探測本機（`<dev_home>/runtime/sockets/api.sock` 的 `system.doctor` 1 秒內回應＝running，網址只收 http／https）。
- **ADM-27** — admin 的看板頁面（計畫 `2026-10-31-dev-workshop-split` S2，`packages/official/admin/pages/`，做法同衣櫃）：`[[contributes.page]]` 兩頁「發版」（`release.tsx`，ADM-21、ADM-23）與「開發家」（`devhome.tsx`，ADM-8、ADM-15），`[[contributes.menu]]` 放「工作」群組。頁面只讀 `admin.release`／`admin.devhome` 的 `current`（15 秒重讀），「重新檢查」寫一張 `admin.request`（`refresh`）等程式回填 done；開單並開工（DEV-124）：確認後 `tasks.create` 開成 `idea` 再 `tasks.update` 改 `doing`，才會開工作 session 把單送給秘書（SES-27）；改狀態失敗時單已開好，畫面改連到那張單並說「還沒開工」，不留確認框（免得開出重複單）。找沒結束的單用 `tasks.list`、admin 秘書在不在用 `web.get_roster`（沒有這位就說去「設定 → 秘書」開 admin 職位）。頁面不跑 git、不讀 repo、不新增 API。畫面上的時間（算好的時間、正式版、測試過的版本、每晚測試）寫成「11 月 3 日 02:10」（`whenText`，不是今年的多寫年），不直接印程式寫的 RFC3339 字串（2026-11-03 補）。讀不到 main 時「還沒部署的改動」寫「算不出…原因在上面的說明」（`pendingNote`），不重複上一列的「讀不到 main 的最新版本」（2026-11-03 補）。開單前的確認句是白話：英文開頭的秘書名字前補空白（「給 Helper，」，`nameAfterCJK`）、不放程式碼的反引號（2026-11-03 補）。頁名只由外殼頁首寫，頁面不再放同名的 h1；開發家開著時不多一列「說明：開發家開著」（`homeDetail`，2026-11-03 補）。
- **ADM-28** — 發版頁「還沒有測過的版本」的提示指向按鈕的實際位置與按鈕上的字（「先按上面的『跑發版測試』」），不寫「下面的按鈕」（按鈕排在提示上面）。
- **ADM-29** — 「重新檢查」等 30 秒程式都沒把請求標 done／rejected 時，鈕下方說「admin 的程式 30 秒內沒有回應…先顯示上次算好的」（`waitRequest` 回 `timeout`），不默默當成檢查完。
- **ADM-30** — 開單鈕（部署、發版測試、發正式版）按下開成單後，在「沒結束的單」清單列到它之前照樣顯示「已經有一張在跑了」（不讓按鈕閃回來被按第二次）；清單列過之後就以清單為準，那張單結束了（不在清單、或狀態不再是沒結束的）按鈕就回來，不用重新整理頁面（`trackOpened`）；一直沒列到（單在列到前就結束、或沒拿到單號）時重讀 3 次就放掉，不會永遠卡在「在跑」。
- **ADM-31** — 讀不到這台跑的版本（本機健康檢查問不到）時，`admin.release` 的 `detail` 寫「讀不到這台跑的版本…沒辦法算還沒部署的 commit」，不拿空字串去 repo 找、也不寫成「本機的版本  在 repo 裡找不到」；main 最新照樣讀。
- **ADM-32** — 「發版」「開發家」頁的一列（`Row`）：值短時靠右跟標籤同一行；換到下一行或長到多行時整段靠左（`justify-between`＋值 `text-left`，不用 `ml-auto`：那會把換到第二行的短值又推到右邊），不一行行靠右對齊。（2026-11-03，e2e `admin.spec.ts` 發版頁）
- **ADM-33** — 開發家的卡片標題寫「這台的開發家」，不寫「狀態」（第一列就是「狀態」，重複）。（2026-11-03，vitest `TestDevHomeCardTitleIsNotState`、e2e `admin.spec.ts`）
- **ADM-35** — `scripts/deploy.sh --dry-run` 說清楚會部署什麼：本機看到的 origin/main 是哪個 commit、多久前更新過（看 origin/main 的 reflog，各 worktree 共用；不看每個 worktree 各一份、fetch 別的分支也會變的 FETCH_HEAD；沒有 reflog 就不說）；本機那台（office）上次部署的版本（`bin/.deployed-version`）到 origin/main 差幾個 commit、列出最新 15 個；上次部署的就是 origin/main 時說「一樣、不會重做」，本機 git 找不到那個版本就照實說算不出來，讀不到檔就說不知道；上次部署的比本機的 origin/main 還新就警告本機可能沒 fetch。repo 位置 `$HOME/` 或 `~/` 開頭都認得。別台（mini）要 ssh 才看得到，dry-run 只說看不到；開發家（workshop、mini-dev）不記上次部署的版本（ADM-38），不比；`--rollback` 不說。全部只讀本機 git 與檔案，照樣不 ssh、不連網路、不 fetch。（2026-11-03 設計、2026-11-16 DEV-153 照現在的部署工具重寫；`scripts/deploy-test.sh` 第 20 段）
- **ADM-36** — `scripts/release.sh prepare` 的版號與草稿看得懂這個 repo 的 commit（多半寫中文、不寫 `feat:`／`fix:`）：只認標準類型前綴（`feat`、`fix`、`docs`、`chore`…，大小寫不拘；「`notify: …`」「`dev-111: …`」照沒寫前綴算）；沒寫前綴的，以「修正／修好／修」（不含「修改」）開頭（含去掉開頭的單號或模組名後）、或寫了「review 修」的算修正，其餘算改動。0.x 有新增或改動就 minor+1，只有修正與維護才 patch+1；1.0 起只有 `feat` 才 minor+1。草稿涵蓋上一個正式版到最新 safe 的全部 commit（不限條數、不含 merge）；**只**重新打包看板 dist 的整條不列，其他 commit 結尾的「；重建看板 dist」只剪掉那段、那條照列；開頭寫幾個 commit、請改寫成白話，`next.json` 記 `draft = true`。nightly 過了才串 prepare，prepare 失敗不讓已打 safe 的 nightly 變失敗。（DEV-113，2026-11-04，`make release-test` 的 prepare 段）
- **ADM-37** — `scripts/release.sh notes --notes <檔>` 只換 `next.json` 的發版說明（`draft` 改 false），版號、safe 不動；草稿的 `safe_tag` 不是最新 safe、沒有草稿、檔案不在、空的或只有空白、帶了 `--version`／`--push`／`--force` 都拒絕（結束 1）。`stable` 用還沒改寫的草稿發時，拿掉開頭「（草稿：…）」那行，不進 tag 說明；`status` 說草稿是原樣還是已改寫。「跑發版測試」的單請 admin 秘書過了之後把草稿改寫成白話並用它寫回；發版頁的表單在草稿換了（`safe_tag`、版號或說明變了）時重新帶入，草稿還是原樣時提示「admin 會改寫成白話」。發版頁的提示只講存在的東西：上面有「跑發版測試」鈕（有 admin 秘書）才說「按上面的」，名冊還沒讀到或沒有秘書時不說；也不說「每晚會自己跑」（排程沒裝）。（DEV-113，`make release-test` 的 notes、stable 段，vitest `TestAdminHintsOnlyPromiseWhatExists`、`TestAdminReleaseReadsNextDraft`、`TestAdminNightlyBodyAsksPlainNotes`）
- **ADM-38** — 部署工具換開發家（DEV-157，D-66；`scripts/deploy.sh` → `devhome_one`，位置集中在 `devhome_conf`；做法與每個開發家的差別見 `runbooks/homes.md` 第 6 節）：開發家跑開發用 repo 的 `bin/`、不在家清單裡，另外換，換版用跟正式家同一套（留 `bin.prev/`、`make build`、試跑資料整理、備份、重開、三項檢查、沒過自動換回；不寫 `bin/.deployed-version`）。mini 開發家（目標名 `mini-dev`）在 mini 正式家部署成功、要守的服務都在之後**每次**接著換成同一個 commit；它的 repo 不在 `main`、有沒 commit 的改動（含沒追蹤的新檔）、或 `main` 上有 origin 沒有的 commit 時不動它、白話說原因、結束碼 1，不擋 office；repo、家不在或服務沒在跑就跳過（不算失敗）；換版前後各用那個家的 `evergenie say` 傳一句話給 `art`（開頭「部署工具：」），傳不到不算失敗。開發家的服務管的是另一個家（沒設自己的 `service_label`）、或讀不到正式家部署的 commit 時不換、結束碼 1。office 開發家（`workshop`）照 D-53 預設不跟著換。守它的測試：`scripts/deploy-test.sh` 第 19 段（19a～19ai，`make deploy-test`）；dry-run 不執行另有 `cmd/evergenie` → `TestDeployScriptDryRun`。
- **ADM-39** — 生圖職位 `art` 的樣板在這個套件（`agents/art/agent.md`、`[[contributes.agent]] id = "art"`；DEV-160，作者 2026-11-15：一般使用者的家沒有生圖秘書，只有開發家有，D-67）：開發工坊只在開發家開著，所以一般家「職位與秘書」的可加清單、設定精靈、歡迎頁都沒有 `art`（看板只列啟用中套件帶的職位，WEB-47、WEB-176），`evergenie packages sync secretaries --agent art` 回 `NOT_FOUND`、`packages sync admin`／`ClaimNotify` 回「已停用」（PKG-12、PKG-40）；沒有在核心或頁面另寫「是不是開發家」的判斷。樣板標頭照舊 `optional: true`（選用職位，PKG-12）：開發家的設定精靈、歡迎頁、整包同步也不帶出它，主人在「職位與秘書」頁「選用的職位」自己加。一般家主人自己建一個叫 `art` 的職位（`evergenie agents new art …`）不套這份官方職責（`TemplateDutiesRef` 只看啟用中的官方套件，PKG-63）：那是他自己的職位，職責寫在家裡。**已經有 `art` 的家照舊**：名冊、職責、記憶都不動——同步 `secretaries` 不再碰她，開發家同步 `admin` 時家裡已經有就回 `same`、不寫職責（PKG-63）；家的遷移 `2026-11-12-official-duties` 只轉那次就有的職位（agent 卡 AGT-38）；DEV-157 之後從看板認領、名冊記著 `duties_from: secretaries/art` 的，讀職責時照樣對到 `admin/art`（`duties.go` 的 `movedDutyRefs`，PKG-63）。原本「你主動照顧的事」「界線」的內容不變（DEV-157 寫的，加上 DEV-160 的換圖請求與「不要自己改 `adopted`」）；2026-11-16 起照 secretaries 卡 SCR-5 的固定段落寫（DEV-161 補談，作者：角色設計師兼美術指導，八項基本知識，沒有可選知識；版權只提醒一句、不擋、不用先問主人）。測試見下面「測試計畫」。
- **ADM-40** — 上線程式 `evergenie-ship`（DEV-190；`packages/official/admin/cmd/evergenie-ship`、`internal/ship`；怎麼用見 `runbooks/ship.md`）：發行者開發機上的一支獨立程式，由 launchd 常駐，不隨任何一個家啟動。`make build` 會編它，發行檔不帶執行檔（`scripts/dist.sh` 的 `BINS` 沒有它，`scripts/dist-test.sh` 守著「剛好六支」）；原始碼跟著這個套件出去，沒有設定檔與私人正本時什麼都不做。主機名、資料夾、帳號只寫在 repo 外的 `~/.evergenie-release/ship.json`（`config.go` → `Config`；打錯欄位就拒絕）。引擎不寫死：安裝時指定哪一支，用「讀一個 JSON、回一個 JSON」的 `ask` 問（engine-claude 卡 ECL-73）。測試 `TestLoadConfigRejectsMistakes`、`TestInstallDryRoot`。
- **ADM-41** — 一件的流程（`store.go` → `State`、`machine.go` → `Ship.Step`）：排隊 → 合併 → 檢查與審查 → 分級 →（紅級等主人）→ 寫進正本與複本 → 開發家 → 觀察 → 其他家 → 觀察 → 好了；離開的路是退回給交件的人、已退版、已退掉。一次只做一件；已經動到正本或家的先做完，再來是主人要退的，所以退已經上完的件會插到還沒動到家的件前面，正在跑的檢查也先關掉、之後重來。一件一個 JSON（原子寫入、落到硬碟才算），每換一步先存再動手。交件的指令只新增檔案，之後只有拿著檔案鎖的那支常駐會改。部署與完整檢查開在自己的行程群組、結束碼寫進檔案（`job.go`），常駐那支被關掉時它們繼續跑，重開後接著等；部署沒留下結束碼時先查家現在跑哪一版再決定要不要重做。常駐那支自己被關掉時看不到家，不算家壞掉。進度檔讀不懂就什麼都不動。通知先寫好再存狀態，中間被關掉最多重複說一次，不會沒人知道。測試 `TestSecondItemWaitsAndIsTestedOnTopOfFirst`、`TestUndoGoesBeforeUnshippedItem`、`TestRestartMidCheckContinues`、`TestShutdownIsNotAHomeFailure`、`TestLostDeployChecksVersionBeforeRedoing`、`TestRestartAfterPushDoesNotPushAgain`、`TestConcurrentSubmitsGetDistinctIDs`、`TestCorruptItemStopsEverything`、`TestNoticeIsWrittenBeforeState`。
- **ADM-42** — 合併（`machine.go` → `merging`、`git.go`）：交件認 commit，之後再推的不算、改寫過就退回。用 `--no-ff` 合到當下的正本；只有看板 dist 衝突、或兩邊都改了前端時重新打包，其他衝突退回。自己做的 commit 用固定署名，不用這台電腦設定的人名與信箱（會公開）。測試 `TestConflicts`、`TestReturnsWhenBranchRewrittenOrNoScreenshot`。
- **ADM-43** — 檢查（`machine.go` → `checking`、`scan.go` → `scanRange`）：先私人字，再同時跑完整檢查與三位審查，兩邊都有結果才一次退回。
  - 私人字只掃 git 物件，不信 checkout 出來的檔：合併後的樹、這件的**每一個 commit**（原文連同所有標頭，與當時的檔案內容），因為先寫後刪的字會跟著歷史公開。有不認得的標頭、路徑只差大小寫或蓋得到放行清單、檔名有奇怪的字、有子模組，都當命中退件。放行清單只認合併後那一版的。圖片、二進位檔、包在文字裡的圖片或超長編碼，程式看不出內容：升紅。說出去的命中只留檔名、行號、類別，不寫那個字。
  - 改到檢查工具的件，它自己的檢查要過，再換回正本那一版的工具跑一次（會搶先的 `GNUmakefile`、`makefile` 先刪掉），沒過就升紅並說明。
  - 改到畫面沒附截圖就退回。改到看板打包檔的，從原始碼強制重新打包、要一模一樣（完整檢查只比 `.source-hash`，手改過的看不出來；審查也看不到打包檔的內容）。
  - 檢查沒過但正本在檢查途中換了，重新合併再測，不退件、不算次數。等不到全機共用的測試鎖是環境的問題，重跑、不退件；排隊的時間不算進檢查的時限，加起來超過 1 小時寫在 `status`、3 小時通知一次。
  - 測試 `TestSubmitWithPrivateHistoryIsReturned`、`TestScanMessageCannotBeShadowedByFiles`、`TestScanSeesMergedTagText`、`TestScanRefusesUnknownCommitHeader`、`TestScanRefusesCollidingPaths`、`TestScanRefusesSubmodules`、`TestScanSeesSymlinkTargets`、`TestScanHitsNeverQuoteTheText`、`TestPublishStopsForPackedOrUnreadableText`、`TestHistoryScanIgnoresAllowListInsideTheCommit`、`TestHandEditedDistIsReturned`、`TestFailedCheckOnMovedLiveIsRetested`、`TestBusyTestLockDoesNotReturnItem`、`TestLongLockWaitIsReported`、`TestLockWaitDoesNotCountAsRunning`、`TestFailingCheckReturnsWithoutTouchingAnyHome`、`TestDrillBadChanges`。
- **ADM-44** — 分級（`grade.go`）用白名單：路徑不在 `autoPaths`（可以自動上線的資料夾）裡就是紅，`redPaths` 再把裡面不能自動的挑出來；比對不分大小寫，改名的新舊位置都算，取最高。
  - 一律紅：符號連結、子模組、權限位元改變、隱藏檔、新的頂層資料夾、全新的套件、建置與測試設定、相依套件、講誰可以做什麼的規則文件。
  - 看內容：非測試程式的新增行有刪檔、執行外部程式、對外連線、寄信或推播就紅；平常算綠、但本來就會刪檔或執行外部程式的檔，改到就紅。
  - 測試逐檔比：被刪、被跳過、檢查或測試變少、改名成平台字尾、搬進 `testdata` 或 `_` 開頭的資料夾，都升紅。
  - 查不到單子或看不出是主人交代的升紅（跟核心的 `ownerCriteria` 同一套判斷）：單子要在進行中，而且是主人開的、有主人給的驗收條件，或掛在主人確認過、進行中、不是期間目標的目標下。同一張單退過 2 次再交升紅。審查只能往上調。
  - 退掉以前上過的件照黃級走，不因為它本來是紅級又卡住；改過資料格式的例外，仍要人看（舊版讀不懂新格式的資料）。
  - 測試 `TestGradePath`（每條規則舉一個 repo 裡真的檔）、`TestFileModesAreRed`、`TestNewPowersAreRed`、`TestFilesWithPowerAreRed`、`TestUntouchedPowersStayGreen`、`TestWeakenedTestsAreRed`、`TestTaskWithoutOwnerIsRed`、`TestTaskFromOwner`、`TestThirdRoundNeedsOwner`、`TestUndoHandLandedItem`、`TestUndoOfDataFormatNeedsOwner`。
- **ADM-45** — 三位審查（程式、資安、隱私；`review.go`）：各自看差異與改到的檔全文，沒有工具，互相看不到結論。每次在一個新的空資料夾跑，內容裡的 `@路徑` 也不會變成本機檔案（engine-claude 卡 ECL-20）。被審的內容包在隨機記號裡並說明是資料；結論是固定欄位的 JSON、綁著 commit，格式不對或問不到重問一次，再不行升紅；分段後每段都要過，超過上限不審、升紅；說內容裡有對審查下指示的升紅；看不出內容的檔（含不是 UTF-8 的）升紅。只准寫檔名、行號、類別，不引原文；存下來之前再用私人清單掃一次，命中就整段遮掉。測試 `TestParseReviewIsStrict`、`TestUnusableReviewIsRed`、`TestReviewedContentIsFencedAsData`、`TestLargeDiffIsSplitOrRed`、`TestEngineAskerRunsAskCommand`、`TestReviewFindingsAreMaskedBeforeSaving`、`TestUnreadableContentNeedsOwner`、`TestReviewersSeeEveryReadableFile`。
- **ADM-46** — 紅級的同意（`owner.go` → `OwnerCheck`）：看得出是主人本人才算。現在的正式實作 `noProof` 一律當沒同意，通知也不給「好，上線」的按鈕（原因見「已知限制」）；「不要上」不用驗是誰說的。等著的件不擋後面的；後來才同意的不會插到已經在上的前面。由人手放進正本就自己收掉，紀錄寫明沒有核對主人同意，並記下是正本的哪個 commit 帶進它的，之後 `undo` 退得掉；找不到（改寫過再放進去）就說要人手退。測試 `TestApprovedRedDoesNotOvertakeSoaking`、`TestOwnerConsentFailsClosed`、`TestProvenOwnerConsentShips`、`TestWaitingItemShippedByHandIsDone`、`TestUndoHandLandedItem`、`TestUndoRewrittenRedSaysHandNeeded`。
- **ADM-47** — 部署與觀察（`deploy.go`、`health.go`）：部署用上線前那一版的 `scripts/deploy.sh`。部署前先記下每個家的版本、程式資料夾停在哪個 commit、健康檢查、看板、前一小時的錯誤紀錄、測試對話會不會回，之後只跟它比（錯誤紀錄照一樣長的時間比）。要部署的家本來就有紅字時先停下來請人修（部署工具看到任何紅字都會換回）；跟著換的家本來就有紅字，沒換成不怪這一件；這次沒換成的家，完成的通知會寫。
  - 連續 3 次變差才退。連不到先重試，連續 5 次才停下來找人；一個家連不到不擋別的家的判斷。測試對話沒回時，再問一個沒換版（或換過而且回過）的家：它也不回就可能是模型服務斷線，不怪這一件。跑的是別的版本（有人直接部署）就停下來找人。
  - 結束碼：0 還要看到家真的跑這一版；1 而且工具說「自動換回上一版」才算這件的錯；1 但什麼都沒動、2、3、4、不認得的都停隊伍、馬上通知、不重試，`resume` 之後先查版本再重做。家沒回應時不推翻「換過了」的紀錄：換過的當成壞了要退，不會又部署一次把唯一的退路蓋掉。
  - 測試 `TestDeployTroubleStopsQueue`、`TestDeployExitOneSwappedBackRollsBackOthers`、`TestSilentHomeIsRolledBackNotRedeployed`、`TestHomeSilentRightAfterDeploy`、`TestFollowerBusyDoesNotBlameChange`、`TestFollowerWithOldTroubleDoesNotBlameChange`、`TestSkippedFollowerIsReported`、`TestSingleBadProbeDoesNotRollBack`、`TestModelOutageIsNotBlamed`、`TestErrorBurstIsSeenEarly`、`TestProbeWorse`、`TestProbeSurvivesOneSSHDrop`、`TestHomeAlreadyOnThisVersion`、`TestDeployScriptStillSaysTheseWords`；跟真的部署工具接起來跑的是 `real_deploy_test.go`。
- **ADM-48** — 退乾淨（`deploy.go` → `rolling`、`restore`、`wentBack`、`requests`）：換過的家照反順序換回（跟著 mini 換的開發家另外換）。每個家都要自己看過才算退好：版本、程式資料夾的 commit、健康狀況都是上線前的樣子，部署工具說好了（或說它自己換回了）也一樣。退之前先查每個家真的跑哪一版，不只信紀錄。
  - 連不到的家先跳過、過一下再試，不擋連得到的；重試過還是不行才停下來找人，通知寫清楚哪些退了、哪些沒退，正本等每個家都好了才撤。
  - 部署斷在「執行檔換了、家還跑舊的」時，重做或退之前都先換回，不然 `bin.prev/` 會被半新的蓋掉。
  - 正本撤掉那一件、推到複本；撤完跟上線前一模一樣就不重測，不一樣要重跑檢查。
  - `undo` 已經上完的當新的一件走一遍；正在觀察的馬上退；還沒上線的取消；退不乾淨就退給人。`keep` 讓正在上的那一件到此為止：留在已經上的家、不上其他家（正本已經被人手推過別的時用）。
  - 測試 `TestRollbackReturnsHomeContent`、`TestRollbackWithoutContentIsNotDone`、`TestToolSwappedBackButStillSick`、`TestRollbackToSickHomeStops`、`TestUnreachableHomeDoesNotBlockRollback`、`TestShortOutageDuringRollbackRecovers`、`TestUndoAfterUnseenDeployReallyRollsBack`、`TestUndoWhileUnreachableStops`、`TestHalfDoneDeployKeepsWayBack`、`TestKeepEndsItemWhereItIs`、`TestBrokenReleaseRollsBackAndNextItemIsClean`、`TestLateFailureRollsBackEveryHome`、`TestRollbackFailureStops`、`TestUndoAcrossLaterItem`、`TestUndoConflictIsReturned`、`TestUndoInFlightAndQueued`；真的部署工具 `TestRealRollbackReturnsEverything`、`TestRealAutoSwapBack`、`TestRealRollbackBlockedByLocalEditStops`。
- **ADM-49** — 不半夜重開家（`config.go` → `Config.room`）：安靜時段（預設 22:00～07:01）不部署也不退回。每個家開始部署前都重算一次：要留得下這一批還沒上的家（跟著 mini 換的開發家要另外編，也算）、觀察加退回的時間，留不下就等到早上；解除暫停之後也一樣。觀察過夜時壞了先馬上通知，早上才退。測試 `TestQuietHoursNeverRestartHomes`、`TestTimeIsCheckedBeforeEachHome`、`TestOvernightFailureWaitsForMorning`、`TestUndoAtNightWaits`。
- **ADM-50** — 每週公開推送（`publish.go` → `Publish`）：沒有暫停、沒有正在上線或觀察的、公開的那份是正本的祖先、現在的樹與範圍內每一個 commit 都過 ADM-43 的私人字檢查、沒有程式看不出內容的新檔（圖片、二進位檔、包在文字裡的圖片）——全部成立才快轉推，不強推、不帶 tag。任何一項不成立或沒檢查成：不推、通知，沒有放行的開關；要推就由人看過、主人答應後照 `runbooks/public-release.md`「人手推」做，這支看到公開的那份跟上了就接著走。只檢查模式不推，不管從哪裡叫。測試 `publish_test.go` 整份（`TestCheckOnlyModeNeverPublishes`、`TestPublishStopsForNewBinaries`）。
- **ADM-51** — 停著有兩種，分兩個檔、誰也蓋不掉誰。有人叫停（`paused`）：交進來的只排隊、不開始換下一個家，正在換的換完，公開推送也停。程式自己停下來等人處理（`stuck`）：什麼都不往前推。兩種都照樣看著已經換過的家，壞了照樣退回；`stuck` 時又變差會再發一則緊急通知，同一個原因不重複說。主人這時要退正在上的那件也退得掉；已經走完的要先解除（`undo` 會說）。`resume` 一次解一個，先解等人處理的，主人的叫停還在就說清楚。停下來的記號同時記在那一件自己身上；兩個都寫不進硬碟時，常駐那支記在記憶體裡、不再動任何家，重開後照留下來的部署結果再停一次。測試 `TestPauseOnlyQueues`、`TestPauseStillWatchesAndRollsBack`、`TestPauseBetweenHomesStillWatches`、`TestStuckKeepsWatchingAndRollsBack`、`TestUndoWhileStuck`、`TestStuckWithoutMarkerStaysStopped`、`TestStuckOnReadOnlyDisk`、`TestOwnerPauseAndStuckAreSeparate`、`TestOwnerPauseSurvivesStuckResume`。
- **ADM-52** — 上線程式的通知（`notify.go`）：先存 `outbox/` 再送，送不到過一分鐘再送；平常那個家送不到就依序改送別的家（`notify.fallback`，沒寫是開發家、office、mini），一則送不出去不擋後面的，`status` 說有幾則送不出去。「上線了」「已退回」「公開推送做好了」是例行報告，放系統那一道、不推手機（法律第 5 條）；停下來要人看的才推。測試 `TestNotificationIsRetried`、`TestNotifyFallsBackToAnotherHome`、`TestOneBadNoticeDoesNotBlockOthers`、`TestRoutineReportsDoNotPush`。
- **ADM-53** — 上線程式自己死了要有人知道：常駐時每分鐘寫一次心跳（跑檢查時也寫；一步卡得比最長的檢查還久就不寫），這個套件在開發家的程式每 5 分鐘看一次（`internal/run/shipwatch.go`），停超過 10 分鐘、隔幾分鐘再看還是停著就通知主人，同一次只說一次；沒裝過上線程式就不管。所以套件要 `notify` 權限。`evergenie-ship status` 也看得到最後心跳。測試 `internal/run` → `TestShipSilenceIsReported`、`TestStatusShowsHeartbeat`。

## NEVER
None.（詳細卡在 P6–P8 開工時補。）

## 職責
發版流程、官方內容製作工具、UX review 工具化（D-13）、相容檢查、除錯頁；只給開發家的職位樣板（生圖 `art`，ADM-39）。

- 自動上線：交件、檢查、審查、上線、觀察、退回、每週公開推送、通知與心跳（ADM-40～ADM-53）。

## 不負責
使用者的家的其他業務 → 其他模組；沒啟用 admin 套件的家沒有這些頁面與程式。

## 介面
`admin` 套件（附程式＋看板頁面，ADM-25～27）；沒有自己的 API，資料走 `api.vault` 的 `admin.*` 種類，開單走 `tasks`。`[[contributes.agent]]` × 1（`art`，選用職位，ADM-39）。
指令 `evergenie-ship`（ADM-40；子指令與結束碼見 `runbooks/ship.md`）。

## 事件
None.（開工時補。）

## 儲存
None.（見各自引用的 `schemas/`；開工時補。）

## 依賴
`sdk`

## 錯誤
None.（開工時補。）

## 不變條件
- 發版（nightly／safe／release）、版號、release notes（ADM-22）；發版整套測試（ADM-24）。
- 官方內容製作：角色、衣服（設計中的草稿）、圖庫、生圖技能、出角色包。
- 核心不認得 admin：沒有 `/admin/`、`dev` 服務、DEV 單、發行者旗標；拿掉 `packages/official/admin`，`go build ./...` 照樣過。
- 隱藏版不進角色包。
- 發版前的相容檢查：fixture 家跑新核心，官方套件都要通過新協定（ADM-24）。
- 深度除錯頁：原始佇列、引擎事件 log、分身連線；一般使用者只在設定看簡單的健康狀態。
- 部署：先 mini 後 office、mini 沒過不碰 office；檢查沒過自動換回舊版並以非 0 結束；`--dry-run` 不執行任何東西；`--rollback` 換回上一版並再檢查。
- 部署工具先換成 origin/main 的 `scripts/deploy.sh`（只動 remote-tracking、不改工作資料夾；`--dry-run` 不 fetch 不換）；mini 部署前後只讀 `launchctl list` 比對要守的服務（名稱樣式寫在 repo 外的部署設定，`runbooks/release.md`「部署工具的細節」），少了、常駐型停了、或定時型上次結束碼不是 0 就大聲報錯、結束碼 4，不碰那些服務；`--workshop` 只在 office 成功後才動工坊，工坊的 repo 不在 main 或有沒提交的改動就不動（D-53）。
- mini 正式家部署成功後接著換 mini 開發家：換成同一個 commit；repo 不乾淨或不在 main 時一個檔都不蓋、結束碼 1、office 照樣部署；檢查沒過自動換回舊版；開發家不在或沒在跑就跳過；傳話失敗不影響結果；mini 正式家沒過或要守的服務少了時不碰開發家（ADM-38）。
- `make release-check` 只跑檢查、不部署不推；HEAD 不是 origin/main（或推得上去的快轉）或工作樹不乾淨時，就算全過也不說可以部署（D-53）。
- `make web-ci`／`make check` 的 biome 看整個 `web/`（含 `e2e/`）（D-53）。
- 開發家的 `[runtime] url` 只有 http／https 會變成連結，`javascript:` 之類丟掉。
- 一般家（開發工坊沒開）可加的職位沒有生圖 `art`；開發家有、標選用；已經有 `art` 的家升級、同步後職責一個字都不變（ADM-39）。
- 發版頁：還沒部署的改動列出來，部署按鈕先確認再開部署單（body 含版本與每個 pending commit）；admin 秘書已有同一種沒結束的單時換成連到那張；沒有 admin 秘書時說去哪裡開，不顯示按鈕。
- 發版頁的正式版區：列出上一個正式版、最新測試過的版本、上次每晚測試（沒過的步驟紅字）；版號必須是 x.y.z 且比上一個正式版大、發版說明不能空，不合就停用按鈕；按了先在畫面內確認才開「發正式版 x.y.z」的單（body 含版號、測試過的版本與發版說明全文）；已有沒結束的發版單時換成看那一張；沒有測過的版本時說先跑每晚測試；總覽版本卡多一行正式版（ADM-23）。
- 上線程式：沒過檢查的東西不會動到任何家；退回之後家是上線前那一版、正本沒有那一件；看不清楚（沒檢查成、連不到、不知道是誰答應的）一律不往前（ADM-43、ADM-46～ADM-48、ADM-50）。

## 測試計畫
- admin 套件（`packages/official/admin/internal/run/run_test.go`）：`TestComputeReleaseFromFakeRepo`、`TestComputeReleaseMissingRepo`、`TestDevHomeUnsetStoppedRunning`、`TestDevHomeURLOnlyHTTP`、`TestLoadConfig`、`TestServiceRoundAndRequests`、`TestServiceRoundReplacesLegacySites`；頁面 vitest `pages/lib/release.spec.ts`（「按鈕開單並開工」、`TestAdminToReleaseLegacySites`、`TestAdminToDevHomeUnknownStateAndBadURL`、內文與版號檢查、`TestAdminWaitRequestTimesOut`、`TestAdminOpenedTaskReleasedAfterItEnds`、`TestAdminWhenTextPlain`、`TestAdminPendingNoteNoRepeat`、`TestAdminConfirmNameSpacingAndPlain`、`TestAdminHomeDetailHiddenWhenRunning`）；e2e `web/apps/board/e2e/admin.spec.ts` 的 `TestAdminPagesDeployButtonComesBackAfterTaskEnds`（啟用套件、灌 `admin.release`、開部署單→結單後按鈕回來、頁名只有一個、確認句白話；ADM-30、ADM-27 補）。
- 發版工具：`scripts/release-test.sh`（`make release-test`；Go `cmd/evergenie` → `TestReleaseScript`、`TestReleaseScriptUsage`）；部署：`scripts/deploy-test.sh`（`make deploy-test`，第 16～18 段是 D-53 的守服務、工坊、換成 origin/main 的工具，第 19 段是 ADM-38 的 mini 開發家，第 20 段是 ADM-35 的 dry-run 列出差哪些 commit；`TestDeployScriptDryRun`）；部署前檢查：`TestReleaseCheckScript`；相容與整套：`TestCompatAndReleaseE2EScriptsUsage`、`TestCompatScriptSDKAdditiveOnly`。
- 生圖職位只在開發家（ADM-39）：Go `internal/feature/packages/pkg/devart_test.go` → `TestArtNotAddableWithoutDevPackage`（一般家每個入口都加不了）、`TestArtOptionalWhenDevPackageEnabled`（開發家列出、標選用、指名才建）、`TestExistingArtKeepsDutiesAfterTemplateMoved`（主人自己建的 art 同步後一個位元都不變）、`TestOldSecretariesArtRefStillReadsDuties`（記著舊 ref 的照樣讀得到職責），`manifest_test.go` → `TestOfficialPackagesDiscovered`，`cmd/evergenie` → `TestOfficialDutiesMigrationLeavesOwnArt`、`TestOfficialDutiesKnowledgeFormat`（`art` 的職責照 SCR-5 段落順序、沒有可選知識）；vitest `functions.spec.ts`「開發工坊沒開的家（一般家），可加的職位沒有生圖 art」；e2e `closet.spec.ts` → `TestNoArtOnOrdinaryHome`、`admin.spec.ts` → `TestArtListedOnDevHome`；`scripts/clean-install-test.sh` 2b 段（新家候選與選用的職位都沒有 `art`）。
- 上線程式（ADM-40～ADM-53）：`packages/official/admin/internal/ship/*_test.go`，暫存的 git repo 加假的部署指令、家、審查、看板與時鐘；`real_deploy_test.go` 改用真的 `scripts/deploy.sh`，配部署測試那套假指令（`scripts/lib/deploy-fakes.sh`）；每條規則後面列了守它的測試。演習是 `drill_test.go`（`TestDrillBadChanges`、`TestDrillGoodChanges`），預設用假的審查，可以改用真的（檔頭寫了怎麼開）。看家的部分（`health_test.go`）用真的 socket 與假的 ssh。

## 設計決定
- **D-12** — admin 是發行者的工具，判斷「拿掉它，使用者的家照樣完整運作」：發版、官方內容製作（角色、衣服、圖庫、生圖技能）、發版前的相容檢查、深度除錯。特權：admin repo 私有＋家的 `publisher = true`，不另做權限系統。畫面是獨立 SPA `/admin/`（自己的 bundle 與 router，可另外裝成 PWA），使用者的看板不含 admin 的程式。**2026-10-31 改（計畫 `2026-10-31-dev-workshop-split` W5、W6）**：發行者旗標與 `/admin/` 拿掉；是不是開發 EverGenie 的家＝有沒有啟用 admin 套件，頁面掛在看板裡；開發另開一個家（工坊家）跟日常分開。
- **D-35** — 一台可以有**正式家**（跑發佈過的版本）與**開發家**（開發時才開：fixture 資料、自己的 tmux socket、自己的 port、不推播、不連其他台）；家的位置、tmux socket、看板 port、RC 名稱都能依家覆寫。開發與修 bug 在 office（開發家、repo、開發用秘書在 office）；mini 只跑正式版；部署先 mini 再 office，相容靠 `sdk` 型別快照（流程 `runbooks/release.md`）。開發用 `/admin/`：開發用秘書的聊天、開發任務 `DEV-<n>`（存正式家 `vault/admin/`，跟 `SEC-<n>` 分開、日常看板看不到）、開發家狀態、發版與除錯頁。 **2026-10-31 改（計畫 `2026-10-31-dev-workshop-split`）**：`/admin/` 與 DEV 單拿掉，開發另開工坊家；開發家狀態由 admin 套件的程式與頁面看（ADM-26、ADM-27）。
- **D-53** — 部署流程少靠人記（2026-11-03）：①部署工具自己換成 origin/main 那一份（部署的一定是 origin/main，工具也該是；以前要開暫存 worktree 手動 checkout；`--rollback` 例外用手上這份，壞的可能正是新推的工具）。②部署目標那台上不歸部署工具管的家或程式（例另一個家 `family`）的服務與網址不能斷，由工具守：部署前後只讀比對 launchd 名稱（樣式寫在 repo 外的部署設定，repo 裡不寫死；產品名不比，改名前建的服務也守得到），少了就大聲報錯、結束碼 4（`all` 時不再碰 office）；部署前一個都沒看到當成讀錯地方，先不部署；不自動換回（部署本來就不碰它們，換回救不了）、不重開它們。③工坊跑開發用主資料夾的 `bin/`，不在 `~/.evergenie-homes`；`--workshop` 讓 office 成功後順便更新，**預設不做**：工坊是有秘書在工作的家，主資料夾常有別人做到一半的改動，只有在 main 且乾淨時才快轉＋重開，不然說明原因跳過。④`make release-check` 把部署前要跑的自動檢查串起來、跑完全部再給摘要，並檢查測的就是要部署的版本；release-e2e 只在 `FULL=1`（給別的使用者的發版線，維護者自己的部署不經 `upgrade`）。畫面檢查仍是人做。⑤biome 整個 `web/` 只要約 1 秒，web-ci 不再只挑改到的檔（在 main 上 commit 時「改到的」是空的，e2e 檔格式錯會漏到發版前）。
- **D-66** — mini 開發家跟著每次部署換版（2026-11-14，DEV-157）：它是 `art` 做角色與衣服的家，要跟正式家同一版，不能靠人記得去更新。①掛在 `mini` 目標後面自動做、另外給一個只換它的目標 `mini-dev`（補換、換回用），不做成像 `--workshop` 那樣的選項：決定是「每次都換」，要人記得加選項就會漏；也不跟 `workshop` 一樣預設不換，因為工坊的主資料夾常有別人做到一半的改動、重開會打斷正在開發的秘書，mini 開發家的 repo 照規定不直接改。②它沒換成不擋 office、但結束碼 1：其他家不該被一個開發家卡住，可是「沒換成」要有人看到。③沒追蹤的新檔也算改動（工坊只看追蹤中的檔）：`make build` 會把新檔編進去，而且那多半是有人直接在這份上做事，不能蓋。④換成正式家部署的那個 commit、不是當下的 origin/main：兩個家要同一版。⑤服務沒在跑就跳過、不順手開起來：停著多半是有人刻意停的。
- **D-67** — 一般家沒有生圖秘書，`art` 只在開發家（作者 2026-11-15，DEV-160；推翻 DEV-157「`art` 是選用職位、一般家可以加一位」）：做法是把 `art` 樣板從公開的 `secretaries` 搬到開發工坊 `admin`（ADM-39），不在核心或頁面寫「是不是開發家」。理由：①D-12 已經定了「開發家＝開著開發工坊的家」，跟著套件開關走就不用新的判斷，一般家的設定精靈、歡迎頁、「職位與秘書」、認領通知、`packages sync` 全部靠既有的「只列啟用中套件的職位」自動不出現；②樣板照舊標選用，開發家也不會被主動問；③已經有 `art` 的家都是主人自己建的職位（沒有 `duties_from`），樣板從哪來對她們沒有影響，所以不用遷移；DEV-157 部署後從看板認領的會記 `secretaries/art`，讀職責時照樣對到新位置（ADM-39），也不用遷移。開著開發工坊的開發家升級後「選用的職位」就有 `art`。另一條路「`secretaries` 留著 `art`、看板與核心看 `env = "dev"` 決定列不列」沒選：要在精靈、歡迎頁、認領卡、認領通知、同步各加一處判斷，還要再登記一條 env 例外（PLT-20）。代價：開發工坊（含 `art` 樣板）照樣跟著發行的檔案出去（`dev_only` 只管設定頁列不列，PKG-56），一般家 `evergenie packages get admin` 看得到它帶 `art`；一般家主人硬要開開發工坊就會有，這跟其他開發工具一樣由主人自己決定。
- **D-70** — 自動上線放在發行者的套件、跑成獨立程式（2026-12-23，DEV-190）：核心不認得它（D-12），而且它要重開各個家，不能是家的一部分。交件只新增檔案、只有一支常駐會改進度，所以不用資料庫也不會互相蓋掉。一次只做一件：每一件都在「上一件確定留下」之後的正本上測，壞了知道是誰，退的時候也不會牽到別件；代價是排隊，一件綠級從頭到尾約一小時。部署還是同一支 `scripts/deploy.sh`（人手與程式走同一條路，只補上換回時連 repo 內容一起退），部署用 checkout 的來源改指到私人正本。
- **D-71** — 等主人點頭在證明不了是本人時當作沒有（2026-12-23，DEV-190）：核心收通知回答時，`by` 與 `via` 照請求自己報的收，看板與本機 `api.sock` 是同一個處理，同一個帳號底下的程式都能自稱主人；存下來的回答也沒有留是誰答的。用「看起來像」的欄位湊合，等於給每一位秘書一個放行鈕。所以紅級先走人手流程；介面 `OwnerCheck` 留好了，核心能證明時換一個實作就通。
- **D-72** — 部署結束碼 1 分兩種看（2026-12-23，DEV-190）：部署工具的 1 可能是「換上去沒過、已經換回」，也可能是「還沒動就停了」（連不上、資料夾有人改到一半）。後一種不是那件改動的錯，撤掉它反而錯，所以停下來找人。分辨靠工具輸出的一句話，有測試守著那句話還在。

## 已知限制
- 自動上線的紅級同意（ADM-46）：現在沒有可靠的證據分辨是不是主人本人按的，紅級一律走人手流程。要能用，核心得先做到：從 `api.sock` 來的請求不能自稱主人，而且回答存下是誰、經哪裡答的。
- 自動上線防的是失手，不是防存心繞過的程式：秘書、交件裡的測試與上線程式是同一個系統帳號，任務單的「誰開的」也是呼叫的人自己報的。直接推正本由正本的 hook 擋；直接跑 `scripts/deploy.sh` 這支擋不住，只會在觀察時發現版本不對、停下來通知。
- 上線程式防的是失手，不是存心：它跟各家的秘書用同一個系統帳號，能改檔案的程式就能改隊伍、設定或直接跑部署。誰交代的也是秘書自己標的（單子的 `criteria_owner`），程式只能照著看，看不出標得對不對。
- 上線程式沒在真的兩台機器上部署過（DEV-190 只用假的部署指令與假的 ssh 測）。
- 部署工具守服務（D-53）：定時型（plist 有 `StartInterval`／`StartCalendarInterval`，例 `com.<產品名>.<家>.tick`）跑完沒有 PID 是正常待命，不算停；曾因此誤報 ✗✗，已修（DEV-119）：看最後結束碼與有沒有在跑，定時型結束碼不是 0 或服務不見了才報。定時型的認法是 `launchctl print` 有 `run interval`／`calendarinterval`，或 `~/Library/LaunchAgents/<名稱>.plist` 有那兩個鍵（任一個成立）；部署前就不正常的（停著、定時異常）不怪部署；事件觸發型（`WatchPaths` 等）仍歸「停著」（跟以前一樣）；`launchd` 的 `KeepAlive`＋定時混用沒測過。
