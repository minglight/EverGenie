# shellcheck shell=bash
# scripts/deploy.sh 的測試用的假指令：scripts/deploy-test.sh 與上線程式的測試（packages/official/admin/internal/ship）都 source 這一份。
#   mkfakes <資料夾>：把假的 ssh／evergenie／make／curl／launchctl 寫進去，放在最前面的 PATH 用。
#   fakestate <資料夾>：把 EVERGENIE_FAKE 指的資料夾（各種記錄、情境開關、假的服務清單、假的家目錄）清成一開始的樣子。
# 情境：$EVERGENIE_FAKE/mode 寫哪一種壞法，bad-version 寫哪一版會壞。

# ---- 假的指令 ----------------------------------------------------------------------------------------
mkfakes() {
  local f="$1"
  mkdir -p "$f"
  cat >"$f/ssh" <<'EOF'
#!/usr/bin/env bash
# 假 ssh：記下呼叫，只認 test-mini（測試設定檔給的 mini），把最後的指令在本機跑
opts=""; while [ "$1" = -o ]; do opts="$opts $2"; shift 2; done
echo "$opts" >>"$EVERGENIE_FAKE/ssh-opts.log"
echo "ssh $*" >>"$EVERGENIE_FAKE/ssh.log"
host="$1"; shift
[ "$host" = test-mini ] || { echo "假 ssh：不認得的主機 $host" >&2; exit 255; }
# 斷線：cut 檔第一行是哪一支指令（字串）、第二行怎麼斷（before＝沒送到；after＝做完了才斷；said＝做完、印的字也收到了才斷；background＝那台還在做、這邊先斷）、
# 第三行之後連不上幾次（down 檔）、第四行先放過幾次才斷（空＝第一次就斷）。只斷一次。
if [ "$(cat "$EVERGENIE_FAKE/down" 2>/dev/null || echo 0)" -gt 0 ]; then echo $(($(cat "$EVERGENIE_FAKE/down") - 1)) >"$EVERGENIE_FAKE/down"; exit 255; fi
what="$(sed -n 1p "$EVERGENIE_FAKE/cut" 2>/dev/null)"
if [ -n "$what" ]; then
  case "$*" in *"$what"*)
    skip="$(sed -n 4p "$EVERGENIE_FAKE/cut")"
    if [ "${skip:-0}" -gt 0 ]; then sed -i '' "4s/.*/$((skip - 1))/" "$EVERGENIE_FAKE/cut"; eval "$*"; exit; fi
    how="$(sed -n 2p "$EVERGENIE_FAKE/cut")"; sed -n 3p "$EVERGENIE_FAKE/cut" >"$EVERGENIE_FAKE/down"; rm -f "$EVERGENIE_FAKE/cut"
    case "$how" in
      after) (eval "$*") >/dev/null 2>&1 ;;
      said) (eval "$*") ;;
      background) (eval "$*") >/dev/null 2>&1 & sleep 0.3 ;;
    esac
    echo "假 ssh：斷線" >&2; exit 255 ;;
  esac
fi
eval "$*"
EOF
  cat >"$f/make" <<'EOF'
#!/usr/bin/env bash
echo "make $* (in $PWD)" >>"$EVERGENIE_FAKE/make.log"
v="$(scripts/version.sh)"
mkdir -p bin
# slow-make：編很久（連線斷了它還在那台編）；編到一半的執行檔看得出來
if [ -e "$EVERGENIE_FAKE/slow-make" ]; then echo partial >bin/evergenie; sleep 3; echo "make done" >>"$EVERGENIE_FAKE/make.log"; fi
if [ "$(cat "$EVERGENIE_FAKE/mode" 2>/dev/null)" = build ] && [ "$v" = "$(cat "$EVERGENIE_FAKE/bad-version" 2>/dev/null)" ]; then
  echo partial >bin/evergenie
  echo "假 make：編不過" >&2
  exit 2
fi
# build255：編譯的指令自己回 255（ssh 斷線也是 255，兩件事要分得開）
if [ "$(cat "$EVERGENIE_FAKE/mode" 2>/dev/null)" = build255 ] && [ "$v" = "$(cat "$EVERGENIE_FAKE/bad-version" 2>/dev/null)" ]; then exit 255; fi
echo "built:$v" >bin/evergenie
EOF
  cat >"$f/evergenie" <<'EOF'
#!/usr/bin/env bash
mode="$(cat "$EVERGENIE_FAKE/mode" 2>/dev/null)"
# mini 開發家（EVERGENIE_HOME＝$EVERGENIE_FAKE/devhome；19af 搬到 $EVERGENIE_FAKE/home/devhome）跑的版本另外記，其他家共用 running
rf="$EVERGENIE_FAKE/running"; case "${EVERGENIE_HOME:-}" in "$EVERGENIE_FAKE/devhome" | "$EVERGENIE_FAKE/home/devhome") rf="$EVERGENIE_FAKE/running-dev" ;; esac
running="$(cat "$rf" 2>/dev/null)"
isbad() { [ "$running" = "$(cat "$EVERGENIE_FAKE/bad-version" 2>/dev/null)" ]; }
case "$1 $2" in
  "service restart")
    echo "restart ${EVERGENIE_HOME:-}" >>"$EVERGENIE_FAKE/restarts.log"
    sed 's/^built://' bin/evergenie >"$rf"
    # push-after-mini／dev-ahead：mini 正式家重開的當下 origin 又多了一個 commit（開發家之後才 fetch，看得到它）；
    # dev-ahead 另外有人在開發家的 repo 手動拉到那個更新的 commit。
    if { [ "$mode" = push-after-mini ] || [ "$mode" = dev-ahead ]; } && [ "${EVERGENIE_HOME:-}" != "$EVERGENIE_FAKE/devhome" ] && [ ! -e "$EVERGENIE_FAKE/pushed" ]; then
      : >"$EVERGENIE_FAKE/pushed"
      (cd "$EVERGENIE_FAKE/dev" && echo later >>feature.txt && git commit -q -am later && git push -q origin HEAD:main)
      if [ "$mode" = dev-ahead ]; then git -C "$EVERGENIE_FAKE/devrepo" pull -q --ff-only origin main; fi
    fi
    # guard-lose／guard-stop：模擬重開時「別人的服務」剛好不見／停了（部署工具不該碰它們，只該發現並大聲說）
    if [ "$mode" = guard-lose ]; then grep -v 'agent.family.board' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    # guard-lose-dev：同上，但只在重開 mini 開發家的時候才少
    if [ "$mode" = guard-lose-dev ] && [ "${EVERGENIE_HOME:-}" = "$EVERGENIE_FAKE/devhome" ]; then grep -v 'agent.family.board' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    if [ "$mode" = guard-lose-family ]; then grep -v '[.]family$' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    if [ "$mode" = guard-stop ]; then sed 's/^761/-/' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    # tick-idle／tick-fail／tick-lose：定時型的 tick 部署前在跑（測試先寫好 PID），重開後跑完待命／結束碼 1／不見了
    if [ "$mode" = tick-idle ]; then awk -F'\t' -v OFS='\t' '$3 == "agent.family.tick" { $1 = "-" } 1' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    if [ "$mode" = tick-fail ]; then awk -F'\t' -v OFS='\t' '$3 == "agent.family.tick" { $1 = "-"; $2 = 1 } 1' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    if [ "$mode" = tick-lose ]; then grep -v 'agent.family.tick' "$EVERGENIE_FAKE/launchctl" >"$EVERGENIE_FAKE/l.tmp"; mv "$EVERGENIE_FAKE/l.tmp" "$EVERGENIE_FAKE/launchctl"; fi
    echo "已重開" ;;
  "config get")
    # slow-port：剛重開時核心還沒起來，第一次 config get 連不到（不能因此去打預設的 8850）
    # （兩把 key 都問一次，所以前兩次都連不到）
    if [ "$mode" = slow-port ] && isbad && [ "$(wc -l <"$EVERGENIE_FAKE/slow-port" 2>/dev/null || echo 0)" -lt 2 ]; then echo x >>"$EVERGENIE_FAKE/slow-port"; echo "連不到 evergenie，請確認 serve 在跑" >&2; exit 1; fi
    echo 18850 ;;
  "status ")
    echo "秘書 狀態" ;;
  "service status")
    echo "status ${EVERGENIE_HOME:-}" >>"$EVERGENIE_FAKE/status.log"
    if [ -e "$EVERGENIE_FAKE/dev-stopped" ]; then echo "com.evergenie.dev：已載入，但現在沒在跑"; else echo "com.evergenie.dev：在跑，pid 4242"; fi
    echo "plist：/x/com.evergenie.dev.plist"
    # dev-wrong-service：開發家沒設自己的 service_label，查到的是別的家的服務
    if [ -e "$EVERGENIE_FAKE/dev-wrong-service" ]; then echo "注意：服務管的家（/x/evergenie-home）跟你現在指定的家（${EVERGENIE_HOME:-}）不同"; fi ;;
  "say "*)
    # 傳話：記下哪個家、給誰、內容；有 say-fail 就失敗（例如那個家沒有這個職位）
    echo "${EVERGENIE_HOME:-} $2 $3" >>"$EVERGENIE_FAKE/say.log"
    if [ -e "$EVERGENIE_FAKE/say-fail" ]; then echo "沒有職位 $2" >&2; exit 1; fi
    echo "已送出" ;;

  "doctor "*|"doctor")
    echo "doctor ${EVERGENIE_HOME:-}" >>"$EVERGENIE_FAKE/doctor.log"
    # doctor-ws：只有工坊那個家（EVERGENIE_HOME 結尾 /ws）在新版有紅字
    if [ "$mode" = doctor-ws ] && isbad && [ "${EVERGENIE_HOME##*/}" = ws ]; then echo "【資料】"; echo "  ✗ 工坊的資料庫打不開"; echo "1 項要處理"; exit 1; fi
    # slow：剛重開時新程式還沒起來，第一次 doctor 說沒在跑
    if [ "$mode" = slow ] && isbad && [ ! -e "$EVERGENIE_FAKE/slow-doctor" ]; then : >"$EVERGENIE_FAKE/slow-doctor"; echo "  ✗ evergenie 沒在跑"; echo "1 項要處理"; exit 1; fi
    # doctor-data／doctor-mixed：跟版本無關的紅字（主人的一筆資料寫壞）；mixed 另外還有一項真的壞了。--json 才看得到項目代號
    case "$mode" in doctor-data | doctor-mixed)
      if [ "$2" = --json ]; then
        printf '{"checks":[{"id":"config.version","group":"config","ok":true,"severity":"ok","detail":"核心版本：%s"},{"id":"data.invalid","group":"data","ok":false,"severity":"error","detail":"task X-1 {壞了}"}' "$running"
        [ "$mode" = doctor-data ] || printf ',{"id":"packages.broken","group":"packages","ok":false,"severity":"error","detail":"y"}'
        printf ']}\n'
      else
        echo "  ✓ 核心版本：$running"; echo "  ✗ task X-1 {壞了}"; echo "1 項要處理"
      fi
      exit 1 ;;
    esac
    if [ "$mode" = doctor ] && isbad; then echo "【資料】"; echo "  ✗ 資料庫打不開"; echo "1 項要處理"; exit 1; fi
    # doctor-dev：只有 mini 開發家在新版有紅字
    if [ "$mode" = doctor-dev ] && isbad && [ "${EVERGENIE_HOME:-}" = "$EVERGENIE_FAKE/devhome" ]; then echo "【資料】"; echo "  ✗ 開發家的資料庫打不開"; echo "1 項要處理"; exit 1; fi
    echo "【設定】"; echo "  ✓ 核心版本：$running"; echo "0 項要處理" ;;
  "packages list")
    if [ "$mode" = packages ] && isbad; then echo '{"id":"closet","state":"failed","enabled":true,"error":"載入失敗：連不上"}'; exit 0; fi
    if [ "$mode" = nopackages ] && isbad; then exit 0; fi
    if [ "$mode" = slow ] && isbad && [ ! -e "$EVERGENIE_FAKE/slow-packages" ]; then : >"$EVERGENIE_FAKE/slow-packages"; echo "連不上 evergenie" >&2; exit 1; fi
    echo '{"id":"habits","state":"running"}'; echo '{"id":"closet","state":"running"}'
    # disabled-pkg：停用的套件帶著原因（依賴的也停用了）不算載入失敗
    if [ "$mode" = disabled-pkg ]; then echo '{"id":"closet-mine","state":"rejected","enabled":false,"error":"需要套件「closet」，但它已停用"}'; fi ;;
  "migrate-home --preview")
    echo "preview ${EVERGENIE_HOME:-}" >>"$EVERGENIE_FAKE/data.log"
    if [ "$mode" = preview ]; then echo "套件「health」的資料轉換有 1 筆轉不過去" >&2; exit 1; fi
    echo "複本上試跑沒問題" ;;
  "upgrade --deploy")
    # 部署的資料保護（begin／undo／done）：記下順序與當時 bin/ 是哪一版（undo 要在換回 bin/ 之前，用新版跑）
    echo "$3 ${EVERGENIE_HOME:-} $(cat bin/evergenie)" >>"$EVERGENIE_FAKE/data.log"
    if [ "$mode" = backup ] && [ "$3" = begin ]; then echo "備份失敗，還沒有動任何東西" >&2; exit 1; fi
    if [ "$mode" = undofail ] && [ "$3" = undo ]; then echo "資料還原失敗（備份還在）" >&2; exit 1; fi
    echo "ok $3" ;;
  "upgrade --report")
    echo "report ${EVERGENIE_HOME:-}" >>"$EVERGENIE_FAKE/data.log"; echo "主人自己的套件都正常，沒有要交給秘書的" ;;
  "upgrade --status")
    if [ "$mode" = nostatus ]; then echo "當掉了" >&2; exit 1; fi
    # oldmark／freshmark：上次部署的資料記號還在，放了 300／5 分鐘
    case "$mode" in oldmark) echo "{\"current\":\"$running\",\"deploy_age_minutes\":300}"; exit 0 ;; freshmark) echo "{\"current\":\"$running\",\"deploy_age_minutes\":5}"; exit 0 ;; esac
    # migrated：現在這一版整理過資料；migrated-before：整理資料的是更早的版本；migrated-odd：看不出是哪一版
    case "$mode" in
      migrated) to="$running" ;; migrated-before) to=更早的版本 ;; migrated-odd) to="" ;;
      *) echo "{\"current\":\"$running\"}"; exit 0 ;;
    esac
    echo "{\"awaiting_accept\":{\"from\":\"a\",\"to\":\"$to\",\"migrations\":[\"pkg.health.v2\"]},\"check\":{\"current\":\"別的\",\"list\":[{\"current\":\"別的\"}]},\"current\":\"$running\",\"state\":{\"current\":\"別的\"}}" ;;
  *) echo "假 evergenie：不認得 $*" >&2; exit 64 ;;
esac
EOF
  cat >"$f/curl" <<'EOF'
#!/usr/bin/env bash
mode="$(cat "$EVERGENIE_FAKE/mode" 2>/dev/null)"
rf="$EVERGENIE_FAKE/running"; case "${EVERGENIE_HOME:-}" in "$EVERGENIE_FAKE/devhome" | "$EVERGENIE_FAKE/home/devhome") rf="$EVERGENIE_FAKE/running-dev" ;; esac
running="$(cat "$rf" 2>/dev/null)"
isbad() { [ "$running" = "$(cat "$EVERGENIE_FAKE/bad-version" 2>/dev/null)" ]; }
echo "curl $*" >>"$EVERGENIE_FAKE/curl.log"
if [ "$mode" = board ] && isbad; then exit 22; fi
# slow-port：預設的 8850 是同一台別的家，回的是它的舊 bundle
case "$*" in *127.0.0.1:8850/*) echo '<script type="module" src="/assets/index-OTHERHOME.js"></script>'; exit 0 ;; esac
# slow：剛重開時還是舊程式在回看板（舊 bundle），第二次才是新的
if [ "$mode" = slow ] && isbad && [ ! -e "$EVERGENIE_FAKE/slow-curl" ]; then : >"$EVERGENIE_FAKE/slow-curl"; echo '<script type="module" src="/assets/index-OLDOLD.js"></script>'; exit 0; fi
if [ "$mode" = bundle ] && isbad; then echo '<script type="module" src="/assets/index-ZZZZZZ.js"></script>'; exit 0; fi
echo '<script type="module" src="/assets/index-AAAAAA.js"></script>'
EOF
  cat >"$f/launchctl" <<'EOF'
#!/usr/bin/env bash
# 假 launchctl：認 list 與 print。list 的內容在 $EVERGENIE_FAKE/launchctl（PID Status Label）；有 launchctl-fail 就失敗
# print gui/<uid>/<名稱>：名稱列在 $EVERGENIE_FAKE/timers（一行一個）的是定時型，印 run interval；其他不印（真的 launchctl 也是這樣）
echo "launchctl $*" >>"$EVERGENIE_FAKE/launchctl.log"
[ -e "$EVERGENIE_FAKE/launchctl-fail" ] && exit 1
if [ "$1" = print ]; then
  label="${2##*/}"
  grep -qx "$label" "$EVERGENIE_FAKE/timers" 2>/dev/null && printf '\tstate = not running\n\trun interval = 60 seconds\n'
  exit 0
fi
[ "$1" = list ] || exit 64
printf 'PID\tStatus\tLabel\n'
cat "$EVERGENIE_FAKE/launchctl" 2>/dev/null
EOF
  chmod +x "$f"/*
}

fakestate() {
  local d="$1"
  : >"$d/ssh.log"; : >"$d/restarts.log"; : >"$d/make.log"; : >"$d/curl.log"; : >"$d/doctor.log"; : >"$d/launchctl.log"; : >"$d/say.log"; : >"$d/ssh-opts.log"
  rm -f "$d/mode" "$d/bad-version" "$d/launchctl-fail" "$d/dev-stopped" "$d/dev-wrong-service" "$d/say-fail" "$d/pushed" "$d/cut" "$d/down" "$d/slow-make"
  echo agent.family.tick >"$d/timers"
  rm -rf "$d/home"; mkdir -p "$d/home/Library/LaunchAgents"
  printf '775\t0\tagent.family.tailscale\n-\t0\tagent.family.tick\n761\t0\tagent.family.board\n501\t0\tcom.evergenie.serve\n' >"$d/launchctl"
}
