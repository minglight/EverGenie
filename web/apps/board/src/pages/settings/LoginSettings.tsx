import { ApiError, goLoginOn401, loginTabHeaders, loginTabReady } from "@evergenie/sdk-web";
import { Button } from "@evergenie/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { LoadFailed, LoadingBlock } from "../../components/StateViews";
import { t } from "../../i18n/zh-TW";
import { timeLabel } from "../../lib/format";
import { useNow } from "../../lib/now";
import { reasonOf } from "../../lib/reason";
import { SettingGroup, SettingRow } from "./SettingRow";

/** 看板自己的 /auth/status（board/login.go，DEV-178）；不經核心的 API，所以不在產生的 sdk 裡。 */
export interface AuthDevice {
  id: string;
  name: string;
  os?: string;
  user?: string;
  added_at?: string;
  trusted: boolean;
}

export interface AuthSession {
  id: string;
  label: string;
  device?: string;
  created_at: string;
  last_seen: string;
  current: boolean;
}

export interface AuthStatus {
  enabled: boolean;
  via: "off" | "device" | "session" | "";
  has_password: boolean;
  this_device: AuthDevice | null;
  devices: AuthDevice[];
  sessions: AuthSession[];
}

async function auth<T = AuthStatus>(name: string, body: object = {}): Promise<T> {
  const path = `/auth/${name}`;
  let res: Response;
  await loginTabReady();
  try {
    res = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...loginTabHeaders(path) },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ApiError("unavailable", t("settings.login.offline"));
  }
  if (!res.ok) {
    goLoginOn401(path, res);
    let message = "";
    let field: string | undefined;
    try {
      const err = (await res.json()) as { message?: string; field?: string };
      message = err.message ?? "";
      field = err.field;
    } catch {
      // 不是 JSON：用下面那句
    }
    throw new ApiError("invalid", message || t("settings.error.generic"), field);
  }
  return (await res.json()) as T;
}

export const authStatusQuery = {
  queryKey: ["board-auth-status"] as const,
  queryFn: () => auth("status"),
};

function deviceLine(d: AuthDevice): string {
  return [d.os, d.user].filter(Boolean).join(" · ");
}

/**
 * 設定 → 這台電腦 → 登入（DEV-178）：看板要不要登入、哪些裝置免登入（信任名單）、密碼、登入過的瀏覽器。
 * 開關本身在 home.toml（[web] login），這裡不給按：開了卻沒設好會把自己關在門外，交給秘書照步驟開。
 */
export function LoginSettings() {
  const client = useQueryClient();
  const q = useQuery(authStatusQuery);
  const now = useNow();
  const [error, setError] = useState("");
  // 用密碼登入的瀏覽器把這台加進名單要先打密碼（偷到登入的人不能把自己的裝置加進去）。
  const [trustOpen, setTrustOpen] = useState(false);
  const [trustPw, setTrustPw] = useState("");
  const act = useMutation({
    mutationFn: ({ name, body }: { name: string; body?: object }) => auth(name, body),
    onMutate: () => setError(""),
    onSuccess: (st) => {
      client.setQueryData(authStatusQuery.queryKey, st);
      setTrustOpen(false);
      setTrustPw("");
    },
    onError: (err) => setError(reasonOf(err)),
  });

  if (!q.data) {
    return (
      <SettingGroup title={t("settings.login.group")}>
        {q.isError ? (
          <LoadFailed what={t("settings.loadFailed")} onRetry={() => void q.refetch()} />
        ) : (
          <LoadingBlock />
        )}
      </SettingGroup>
    );
  }
  const st = q.data;
  const me = st.this_device;
  const trustNeedsPassword = st.via === "session" && st.has_password;
  return (
    <SettingGroup title={t("settings.login.group")}>
      <SettingRow
        title={st.enabled ? t("settings.login.on") : t("settings.login.off")}
        hint={st.enabled ? t("settings.login.onHint") : t("settings.login.offHint")}
      >
        <span data-testid="login-state" className="text-[13px] text-muted">
          {st.via === "device"
            ? t("settings.login.viaDevice")
            : st.via === "session"
              ? t("settings.login.viaSession")
              : ""}
        </span>
      </SettingRow>
      <SettingRow
        title={t("settings.login.thisDevice")}
        hint={
          me
            ? `${me.name}${deviceLine(me) ? ` · ${deviceLine(me)}` : ""}${me.trusted ? ` · ${t("settings.login.trusted")}` : ""}`
            : t("settings.login.unknownDevice")
        }
        error={error}
        extra={
          trustOpen ? (
            <form
              className="mt-3 flex flex-col gap-2 md:max-w-[360px]"
              onSubmit={(e) => {
                e.preventDefault();
                act.mutate({ name: "trust_device", body: { current: trustPw } });
              }}
            >
              <input
                type="password"
                className={inputClass}
                autoComplete="current-password"
                placeholder={t("settings.login.currentPlaceholder")}
                aria-label={t("settings.login.currentPlaceholder")}
                value={trustPw}
                onChange={(e) => setTrustPw(e.target.value)}
                required
                data-testid="login-trust-password"
              />
              <div className="flex gap-2">
                <Button type="submit" variant="primary" disabled={act.isPending}>
                  {t("settings.login.trustThis")}
                </Button>
                <Button type="button" onClick={() => setTrustOpen(false)}>
                  {t("settings.login.cancel")}
                </Button>
              </div>
            </form>
          ) : undefined
        }
      >
        {me ? (
          me.trusted ? (
            <Button
              disabled={act.isPending}
              onClick={() => act.mutate({ name: "untrust_device", body: { id: me.id } })}
            >
              {t("settings.login.untrustThis")}
            </Button>
          ) : (
            <Button
              variant="primary"
              disabled={act.isPending}
              onClick={() =>
                trustNeedsPassword ? setTrustOpen(true) : act.mutate({ name: "trust_device" })
              }
              data-testid="login-trust-this"
            >
              {t("settings.login.trustThis")}
            </Button>
          )
        ) : null}
      </SettingRow>
      <SettingRow
        title={t("settings.login.devices")}
        hint={st.devices.length === 0 ? t("settings.login.devicesEmpty") : undefined}
        extra={
          st.devices.length > 0 ? (
            <ul className="mt-2 flex flex-col gap-2" data-testid="login-devices">
              {st.devices.map((d) => (
                <li key={d.id} className="flex items-center justify-between gap-3">
                  <span className="min-w-0 text-[14px]">
                    {d.name}
                    {deviceLine(d) ? (
                      <span className="block text-[12px] text-muted">{deviceLine(d)}</span>
                    ) : null}
                  </span>
                  <Button
                    disabled={act.isPending}
                    onClick={() => act.mutate({ name: "untrust_device", body: { id: d.id } })}
                  >
                    {t("settings.login.remove")}
                  </Button>
                </li>
              ))}
            </ul>
          ) : null
        }
      />
      <PasswordRow st={st} onDone={(next) => client.setQueryData(authStatusQuery.queryKey, next)} />
      <SettingRow
        title={t("settings.login.sessions")}
        hint={st.sessions.length === 0 ? t("settings.login.sessionsEmpty") : undefined}
        extra={
          st.sessions.length > 0 ? (
            <ul className="mt-2 flex flex-col gap-2" data-testid="login-sessions">
              {st.sessions.map((s) => (
                <li key={s.id} className="flex items-center justify-between gap-3">
                  <span className="min-w-0 text-[14px]">
                    {s.label}
                    {s.current ? ` · ${t("settings.login.current")}` : ""}
                    <span className="block text-[12px] text-muted">
                      {[s.device, t("settings.login.lastSeen", { at: timeLabel(s.last_seen, now) })]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                  </span>
                  {s.current ? (
                    <Button
                      onClick={() =>
                        void auth("logout")
                          .catch(() => undefined)
                          .finally(() => window.location.assign("/login"))
                      }
                    >
                      {t("settings.login.logout")}
                    </Button>
                  ) : (
                    <Button
                      disabled={act.isPending}
                      onClick={() => act.mutate({ name: "revoke_session", body: { id: s.id } })}
                    >
                      {t("settings.login.revoke")}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          ) : null
        }
      />
    </SettingGroup>
  );
}

const inputClass =
  "min-h-11 w-full rounded-[10px] border border-border bg-bg px-3 text-[15px] text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus";

function PasswordRow({ st, onDone }: { st: AuthStatus; onDone: (st: AuthStatus) => void }) {
  const [open, setOpen] = useState(false);
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  // 用密碼登入的要打舊密碼；信任的裝置、還沒開登入的不用（忘了密碼從信任的裝置重設）。
  const needCurrent = st.has_password && st.via === "session";
  const save = useMutation({
    mutationFn: () => auth("set_password", { current, password: next }),
    onMutate: () => {
      setError("");
      setSaved(false);
    },
    onSuccess: (res) => {
      onDone(res);
      setOpen(false);
      setCurrent("");
      setNext("");
      setAgain("");
      setSaved(true);
    },
    onError: (err) => setError(reasonOf(err)),
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (next !== again) {
      setError(t("settings.login.mismatch"));
      return;
    }
    save.mutate();
  };
  return (
    <SettingRow
      title={t("settings.login.password")}
      hint={
        saved
          ? t("settings.login.passwordSaved")
          : st.has_password
            ? t("settings.login.passwordSet")
            : t("settings.login.passwordNone")
      }
      error={error}
      extra={
        open ? (
          <form className="mt-3 flex flex-col gap-2 md:max-w-[360px]" onSubmit={submit}>
            {needCurrent ? (
              <input
                type="password"
                className={inputClass}
                autoComplete="current-password"
                placeholder={t("settings.login.currentPlaceholder")}
                aria-label={t("settings.login.currentPlaceholder")}
                value={current}
                onChange={(e) => setCurrent(e.target.value)}
                required
              />
            ) : null}
            <input
              type="password"
              className={inputClass}
              autoComplete="new-password"
              placeholder={t("settings.login.newPlaceholder")}
              aria-label={t("settings.login.newPlaceholder")}
              value={next}
              onChange={(e) => setNext(e.target.value)}
              minLength={8}
              required
              data-testid="login-new-password"
            />
            <input
              type="password"
              className={inputClass}
              autoComplete="new-password"
              placeholder={t("settings.login.againPlaceholder")}
              aria-label={t("settings.login.againPlaceholder")}
              value={again}
              onChange={(e) => setAgain(e.target.value)}
              minLength={8}
              required
              data-testid="login-again-password"
            />
            <div className="flex gap-2">
              <Button type="submit" variant="primary" disabled={save.isPending}>
                {t("settings.login.save")}
              </Button>
              <Button onClick={() => setOpen(false)}>{t("settings.login.cancel")}</Button>
            </div>
          </form>
        ) : null
      }
    >
      {open ? null : (
        <Button onClick={() => setOpen(true)} data-testid="login-set-password">
          {st.has_password ? t("settings.login.change") : t("settings.login.set")}
        </Button>
      )}
    </SettingRow>
  );
}
