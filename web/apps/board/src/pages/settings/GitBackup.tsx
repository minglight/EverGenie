import { api, type BackupGitRepo, type BackupGitStatusResponse } from "@evergenie/sdk-web";
import { showToast } from "@evergenie/ui";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useId, useState } from "react";
import { ActionButton } from "../../components/ActionButton";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { FormDialog } from "../../components/FormDialog";
import { LoadFailed, LoadingBlock } from "../../components/StateViews";
import { t } from "../../i18n/zh-TW";
import { bytesText, timeLabel } from "../../lib/format";
import { useNow } from "../../lib/now";
import { reasonOf } from "../../lib/reason";
import { backupGitQuery } from "./backupQueries";
import { hasTime } from "./backupView";

// 設定 → 這台電腦 → 備份 → git 備份（DEV-175，system GBK-6）：文字與照片影片兩個 repo 各自最後一次記下的時間與大小、
// 文字那個推到哪裡與上一次推的結果（主人可以改）、照片的舊紀錄清掉能省多少與「清掉舊紀錄」（要確認，刪掉的舊照片找不回來）。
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
    </div>
  );
}

function pushLine(s: BackupGitStatusResponse, now: Date): string {
  if (!s.remote) return t("settings.git.remote.none");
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
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const refresh = () => void client.invalidateQueries({ queryKey: backupGitQuery.queryKey });
  const clearRemote = async () => {
    setBusy(true);
    setError("");
    try {
      await api.backup.setGitRemote({ remote: "" });
      showToast(t("settings.git.remote.cleared"));
      refresh();
    } catch (err) {
      setError(t("settings.git.remote.failedSave", { reason: reasonOf(err) }));
    } finally {
      setBusy(false);
    }
  };
  const prune = async () => {
    setConfirm(false);
    setBusy(true);
    setError("");
    try {
      await api.backup.pruneMediaHistory({});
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
              className={`text-[13px] leading-snug break-words ${s.remote && hasTime(s.push_at) && !s.push_ok ? "text-attention-fg" : "text-muted"}`}
            >
              {pushLine(s, now)}
            </p>
            <div className="mt-1 flex flex-wrap gap-2">
              <ActionButton
                tone="outline"
                onClick={() => setEditing(true)}
                data-testid="git-remote-edit"
              >
                {s.remote ? t("settings.git.remote.change") : t("settings.git.remote.edit")}
              </ActionButton>
              {s.remote ? (
                <ActionButton tone="outline" busy={busy} onClick={() => void clearRemote()}>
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
                  onClick={() => setConfirm(true)}
                  data-testid="git-prune"
                >
                  {t("settings.git.prune")}
                </ActionButton>
              </div>
            ) : null}
          </div>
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
            open={confirm}
            title={t("settings.git.pruneTitle")}
            body={t("settings.git.pruneBody")}
            confirmLabel={t("settings.git.pruneConfirm")}
            cancelLabel={t("settings.git.cancel")}
            onConfirm={() => void prune()}
            onCancel={() => setConfirm(false)}
          />
        </>
      )}
      <p className="px-4 py-3 text-[13px] leading-snug text-muted">{t("settings.git.hint")}</p>
    </div>
  );
}
