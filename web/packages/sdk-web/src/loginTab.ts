/**
 * 看板登入的「分頁鑰匙」（DEV-178）：用密碼登入只對那個分頁有效。打對密碼後伺服器導回原頁，網址 #eg-claim= 後面是
 * 一次性的兌換碼（網址會留在瀏覽紀錄裡，所以不放鑰匙本身）；看板一啟動（captureLoginTab）先把它從網址拿掉，
 * 再 POST /auth/claim 換到鑰匙、收進 sessionStorage（只屬於這個分頁，關掉分頁就沒了）。
 * 之後打這台自己的 /api、上傳、/auth 都先等換好（loginTabReady），再帶 X-EG-Tab；新開的分頁沒有鑰匙，第一個請求 401 就到登入頁。
 * 別台看板（來源不同的網址）不帶：那是別台的事，帶了還會多一次跨站預檢。
 */
const STORE_KEY = "eg.login.tab";
const HEADER = "X-EG-Tab";
const CLAIM = /(^#|&)eg-claim=([A-Za-z0-9_-]{20,200})(?=&|$)/;

let ready: Promise<void> = Promise.resolve();

export function captureLoginTab(): void {
  if (typeof window === "undefined") return;
  const { hash, pathname, search } = window.location;
  const m = CLAIM.exec(hash);
  if (!m) return;
  const rest = hash.replace(CLAIM, "$1").replace(/^#&/, "#").replace(/&$/, "");
  window.history.replaceState(
    window.history.state,
    "",
    pathname + search + (rest === "#" ? "" : rest),
  );
  ready = claim(m[2] ?? "");
}

async function claim(code: string): Promise<void> {
  try {
    const res = await fetch("/auth/claim", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code }),
      // 伺服器卡住也別讓這個分頁的請求一直等：換不到就照常送，401 再到登入頁。
      ...(typeof AbortSignal.timeout === "function" ? { signal: AbortSignal.timeout(10_000) } : {}),
    });
    if (!res.ok) return; // 換不到（過期、用過）：下一個請求 401 就到登入頁
    const body = (await res.json()) as { tab?: unknown };
    if (typeof body.tab === "string" && body.tab)
      window.sessionStorage.setItem(STORE_KEY, body.tab);
  } catch {
    // 連不上或收不下（無痕、關了儲存）：同上，下一個請求會到登入頁。
  }
}

/** 登入導回來時要先換好鑰匙；打這台自己的請求前等它（平常是已經好的）。 */
export function loginTabReady(): Promise<void> {
  return ready;
}

/** 這個網址是不是這台看板自己（/ 開頭，或完整網址但來源跟現在這頁一樣：看板連的電腦裡「這台」用完整網址）。 */
export function isOwnOrigin(path: string): boolean {
  if (typeof window === "undefined") return false;
  if (path.startsWith("/")) return !path.startsWith("//");
  try {
    return new URL(path).origin === window.location.origin;
  } catch {
    return false;
  }
}

/** 打這個網址要帶的登入標頭：這台自己、這個分頁有鑰匙才帶。 */
export function loginTabHeaders(path: string): Record<string, string> {
  if (!isOwnOrigin(path)) return {};
  try {
    const tab = window.sessionStorage.getItem(STORE_KEY);
    return tab ? { [HEADER]: tab } : {};
  } catch {
    return {};
  }
}
