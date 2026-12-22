// 使用者訊息裡的附件行（Composer 組的）：`![原檔名](/share/x)` 或 `[原檔名](/share/x)`，整行只有這個。
// 對話紀錄裡開頭的 `!` 可能是全形 `！`：送給秘書時訊息第一個字是 `!`、`/`、`#` 會換成全形（不然平台當成指令，ECL-32），
// 只傳照片的訊息第一行就是 `！[原檔名](/share/x)`；認得兩種，交給 Markdown 前換回 `!`。
const ATTACHMENT_LINE = /^[!！]?\[[^\]]*\]\(\/share\/[^)\s]+\)$/;

/** 把訊息拆成文字和附件行；附件行交給 Markdown 畫成縮圖或下載 chip，文字照原樣顯示。 */
export function splitAttachments(message: string): { text: string; attachments: string[] } {
  const text: string[] = [];
  const attachments: string[] = [];
  for (const line of message.split("\n")) {
    const trimmed = line.trim();
    if (ATTACHMENT_LINE.test(trimmed)) attachments.push(trimmed.replace(/^！/, "!"));
    else text.push(line);
  }
  return { text: text.join("\n").trim(), attachments };
}
