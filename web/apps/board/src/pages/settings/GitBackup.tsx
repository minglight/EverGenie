import { api, type BackupGitRepo, type BackupGitStatusResponse } from "@evergenie/sdk-web";
import { showToast } from "@evergenie/ui";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useId, useState } from "react";
import { ActionButton } from "../../components/ActionButton";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { FormDialog } from "../../components/FormDialog";
import { LoadFailed, LoadingBlock } from "../../components/StateViews";
import { type TextKey, t } from "../../i18n/zh-TW";
import { bytesText, timeLabel } from "../../lib/format";
import { useNow } from "../../lib/now";
import { reasonOf } from "../../lib/reason";
import { backupGitQuery } from "./backupQueries";
import { hasTime } from "./backupView";

// 設定 → 這台電腦 → 備份 → git 備份（DEV-175，system GBK-6）：文字與照片影片兩個 repo 各自最後一次記下的時間與大小、
// 沒放進去的檔（看起來像密鑰、太大、讀不到，GBK-2、8、9）、文字那個推到哪裡與上一次推的結果（主人可以改；設定檔被別的方式改過時
// 先不推、給「確認用這個網址」，GBK-11）、兩個 repo 的「清掉舊紀錄」（都要確認，GBK-5）。
// 判斷都是伺服器做的，這裡只畫（FEN-N3）；看板的操作者就是主人。

const inputClass =
  "w-full rounded-xl border border-border-strong bg-bg px-3 py-2.5 text-base leading-snug text-fg outline-none placeholder:text-muted focus-visible:outline-2 focus-visible:outline-focus";

function Repo({ label, repo, now }: { label: string; repo: BackupGitRepo; now: Date }) {
  return (
    <div data-testid={`git-repo-${repo.kind}`} className="flex flex-col gap-0.5 px-4 py-3">
      <p className="text-[14px] font-semibold">
        {label}
        {repo.running ? t("settings.git.running") : ""}
      </p>
      <p className="text-[13px] leading-snug text-muted">
        {hasTime(repo.last_at)
          ? t("settings.git.repo", {
              at: timeLabel(repo.last_at, now),
              files: repo.files,
              size: bytesText(repo.bytes),
            })
          : t("settings.git.repo.none")}
      </p>
      {repo.error ? (
        <p role="status" className="text-[13px] leading-snug break-words text-attention-fg">
          {repo.error}
        </p>
      ) : null}
      {skips(repo).map(({ key, text }) => (
        <p
          key={key}
          data-testid={`git-skip-${key}-${repo.kind}`}
          className="text-[13px] leading-snug break-all text-attention-fg"
        >
          {text}
        </p>
      ))}
    </div>
  );
}

// skips：上一次沒放進去的檔，一種原因一行（數量＋前幾個路徑）。
function skips(repo: BackupGitRepo): { key: string; text: string }[] {
  const out: { key: string; text: string }[] = [];
  const add = (key: string, n: number | undefined, ex: string[] | undefined, msg: TextKey) => {
    if (!n) return;
    const list = (ex ?? []).join("、");
    out.push({ key, text: t(msg, { n, list: n > (ex?.length ?? 0) ? `${list}…` : list }) });
  };
  add("secret", repo.secret_like, repo.secret_like_examples, "settings.git.skip.secret");
  add("big", repo.too_big, repo.too_big_examples, "settings.git.skip.big");
  add("unreadable", repo.unreadable, repo.unreadable_examples, "settings.git.skip.unreadable");
  return out;
}

function pushLine(s: BackupGitStatusResponse, now: Date): string {
  if (!s.remote) return t("settings.git.remote.none");
  if (s.remote_unconfirmed) return t("settings.git.remote.unconfirmed");
  if (!hasTime(s.push_at)) return t("settings.git.remote.pending");
  if (s.push_ok) return t("settings.git.remote.ok", { at: timeLabel(s.push_at, now) });
  return t("settings.git.remote.failed", {
    at: timeLabel(s.push_at, now),
    reason: s.push_error ?? "",
  });
}

function RemoteDialog({
  open,
  current,
  onClose,
  onSaved,
}: {
  open: boolean;
  current: string;
  onClose: () => void;
  onSaved: (res: BackupGitStatusResponse["remote"]) => void;
}) {
  const id = useId();
  const [url, setUrl] = useState(current);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const res = await api.backup.setGitRemote({ remote: url.trim() });
      onSaved(res.remote);
    } catch (err) {
      setError(t("settings.git.remote.failedSave", { reason: reasonOf(err) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <FormDialog
      open={open}
      title={t("settings.git.remote.dialog")}
      body={t("settings.git.remote.dialogBody")}
      onClose={onClose}
    >
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-3 px-5 pb-5">
        <label htmlFor={id} className="text-[13px] font-semibold">
          {t("settings.git.remote.label")}
        </label>
        <input
          id={id}
          data-testid="git-remote-input"
          className={inputClass}
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder={t("settings.git.remote.placeholder")}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          inputMode="url"
        />
        {error ? (
          <p role="alert" className="text-[13px] leading-snug break-words text-danger">
            {error}
          </p>
        ) : null}
        <div className="flex flex-wrap justify-end gap-2">
          <ActionButton tone="outline" onClick={onClose}>
            {t("settings.git.cancel")}
          </ActionButton>
          <ActionButton
            tone="primary"
            type="submit"
            busy={busy}
            disabled={url.trim() === ""}
            data-testid="git-remote-save"
          >
            {busy ? t("settings.git.remote.saving") : t("settings.git.remote.save")}
          </ActionButton>
        </div>
      </form>
    </FormDialog>
  );
}

export function GitBackup() {
  const q = useQuery(backupGitQuery);
  const client = useQueryClient();
  const now = useNow();
  const [editing, setEditing] = useState(false);
  const [confirm, setConfirm] = useState<"" | "text" | "media">("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const refresh = () => void client.invalidateQueries({ queryKey: backupGitQuery.queryKey });
  const setRemote = async (remote: string, done: string) => {
    setBusy(true);
    setError("");
    try {
      await api.backup.setGitRemote({ remote });
      showToast(done);
      refresh();
    } catch (err) {
      setError(t("settings.git.remote.failedSave", { reason: reasonOf(err) }));
    } finally {
      setBusy(false);
    }
  };
  const prune = async (kind: "text" | "media") => {
    setConfirm("");
    setBusy(true);
    setError("");
    try {
      await api.backup.pruneGitHistory({ kind });
      showToast(t("settings.git.pruneStarted"));
      refresh();
    } catch (err) {
      setError(t("settings.git.pruneFailed", { reason: reasonOf(err) }));
    } finally {
      setBusy(false);
    }
  };
  const s = q.data;
  return (
    <div data-testid="git-backup" className="flex flex-col">
      <p className="px-4 pt-3.5 pb-1 text-[13px] font-semibold text-muted">
        {t("settings.git.title")}
      </p>
      {s === undefined ? (
        q.isError ? (
          <LoadFailed what={t("settings.loadFailed")} onRetry={() => void q.refetch()} />
        ) : (
          <LoadingBlock />
        )
      ) : (
        <>
          {s.problem ? (
            <p
              role="status"
              data-testid="git-problem"
              className="mx-4 my-2 rounded-xl bg-attention-soft px-3 py-2 text-[13px] leading-snug font-semibold text-attention-fg"
            >
              {s.problem}
            </p>
          ) : null}
          <Repo label={t("settings.git.text")} repo={s.text} now={now} />
          <Repo label={t("settings.git.media")} repo={s.media} now={now} />
          <div className="flex flex-col gap-1 px-4 py-3">
            <p className="text-[14px] font-semibold">{t("settings.git.remote")}</p>
            {s.remote ? (
              <p data-testid="git-remote" className="text-[13px] break-all">
                {s.remote}
              </p>
            ) : null}
            <p
              data-testid="git-push"
              className={`text-[13px] leading-snug break-words ${s.remote && (s.remote_unconfirmed || (hasTime(s.push_at) && !s.push_ok)) ? "text-attention-fg" : "text-muted"}`}
            >
              {pushLine(s, now)}
            </p>
            <div className="mt-1 flex flex-wrap gap-2">
              {s.remote && s.remote_unconfirmed ? (
                <ActionButton
                  tone="primary"
                  busy={busy}
                  onClick={() => void setRemote(s.remote ?? "", t("settings.git.remote.confirmed"))}
                  data-testid="git-remote-confirm"
                >
                  {t("settings.git.remote.confirm")}
                </ActionButton>
              ) : null}
              <ActionButton
                tone="outline"
                onClick={() => setEditing(true)}
                data-testid="git-remote-edit"
              >
                {s.remote ? t("settings.git.remote.change") : t("settings.git.remote.edit")}
              </ActionButton>
              {s.remote ? (
                <ActionButton
                  tone="outline"
                  busy={busy}
                  onClick={() => void setRemote("", t("settings.git.remote.cleared"))}
                >
                  {t("settings.git.remote.clear")}
                </ActionButton>
              ) : null}
            </div>
          </div>
          <div className="flex flex-col gap-1 px-4 py-3">
            <p data-testid="git-reclaim" className="text-[13px] leading-snug">
              {s.pruning
                ? t("settings.git.pruning")
                : s.reclaimable > 0
                  ? t("settings.git.reclaim", { size: bytesText(s.reclaimable) })
                  : t("settings.git.reclaim.none")}
            </p>
            {s.prune_result ? (
              <p className="text-[13px] leading-snug break-words text-muted">
                {t("settings.git.pruneResult", {
                  at: timeLabel(s.prune_at, now) || "—",
                  result: s.prune_result,
                })}
              </p>
            ) : null}
            {s.reclaimable > 0 && !s.pruning ? (
              <div className="mt-1">
                <ActionButton
                  tone="danger"
                  busy={busy}
                  onClick={() => setConfirm("media")}
                  data-testid="git-prune"
                >
                  {t("settings.git.prune")}
                </ActionButton>
              </div>
            ) : null}
          </div>
          {hasTime(s.text.last_at) && !s.pruning ? (
            <div className="flex flex-col gap-1 px-4 py-3">
              <p className="text-[13px] leading-snug text-muted">
                {t("settings.git.pruneText.hint")}
              </p>
              <div className="mt-1">
                <ActionButton
                  tone="danger"
                  busy={busy}
                  onClick={() => setConfirm("text")}
                  data-testid="git-prune-text"
                >
                  {t("settings.git.pruneText")}
                </ActionButton>
              </div>
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="px-4 pb-2 text-[13px] leading-snug break-words text-danger">
              {error}
            </p>
          ) : null}
          {editing ? (
            <RemoteDialog
              open={editing}
              current={s.remote ?? ""}
              onClose={() => setEditing(false)}
              onSaved={() => {
                setEditing(false);
                showToast(t("settings.git.remote.saved"));
                refresh();
              }}
            />
          ) : null}
          <ConfirmDialog
            open={confirm !== ""}
            title={
              confirm === "text" ? t("settings.git.pruneText.title") : t("settings.git.pruneTitle")
            }
            body={
              confirm === "text" ? t("settings.git.pruneText.body") : t("settings.git.pruneBody")
            }
            confirmLabel={t("settings.git.pruneConfirm")}
            cancelLabel={t("settings.git.cancel")}
            onConfirm={() => {
              if (confirm !== "") void prune(confirm);
            }}
            onCancel={() => setConfirm("")}
          />
        </>
      )}
      <p className="px-4 py-3 text-[13px] leading-snug text-muted">{t("settings.git.hint")}</p>
    </div>
  );
}
