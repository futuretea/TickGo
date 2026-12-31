import { useId, type FormEvent } from "react";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { checkInsecureRemoteHTTP } from "../../lib/url";

interface SyncAuthFormProps {
  mode: "login" | "register";
  isReauth: boolean;
  serverUrl: string;
  email: string;
  password: string;
  busy: boolean;
  checkingHealth?: boolean;
  healthNotice?: string | null;
  err: string | null;
  onModeChange: (m: "login" | "register") => void;
  onServerUrlChange: (v: string) => void;
  onEmailChange: (v: string) => void;
  onPasswordChange: (v: string) => void;
  onTestConnection?: () => void;
  onSubmit: (e: FormEvent) => Promise<void>;
  onLogout?: () => Promise<void>;
}

const INPUT_CLASS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 text-sm disabled:opacity-60";
const MONO_INPUT_CLASS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 font-mono text-xs disabled:opacity-60";

function AuthModeHeader({
  isReauth,
  mode,
  busy,
  onModeChange,
}: {
  isReauth: boolean;
  mode: "login" | "register";
  busy: boolean;
  onModeChange: (m: "login" | "register") => void;
}) {
  const slider = useSlidingIndicator(isReauth ? null : mode);

  if (isReauth) {
    return (
      <div role="alert" aria-live="assertive" className="rounded-xl border border-amber-500/30 bg-[var(--status-warning-soft)] p-3 text-xs leading-relaxed text-[var(--status-warning-text)]">
        当前账号登录态已过期，请输入密码重新登录以恢复多端同步，或切换为纯本地模式。
      </div>
    );
  }
  const tabCls = (active: boolean) =>
    `relative z-10 min-h-10 rounded-lg py-1.5 transition-colors duration-[var(--duration-fast)] disabled:opacity-50 md:min-h-9 ${
      active
        ? `text-[var(--text-primary)] ${slider.ready ? "" : "bg-[var(--bg-surface)] shadow-[var(--shadow-control)]"}`
        : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
    }`;
  return (
    <div ref={slider.containerRef} role="group" aria-label="账号认证方式" className="relative grid grid-cols-2 rounded-xl bg-[var(--bg-surface-muted)] p-1 text-xs font-medium">
      <SlidingPill ready={slider.ready} style={slider.style} className="rounded-lg" />
      <button type="button" disabled={busy} data-segment-key="login" onClick={() => onModeChange("login")} aria-pressed={mode === "login"} className={tabCls(mode === "login")}>
        登录已有账号
      </button>
      <button type="button" disabled={busy} data-segment-key="register" onClick={() => onModeChange("register")} aria-pressed={mode === "register"} className={tabCls(mode === "register")}>
        注册新账号
      </button>
    </div>
  );
}

function ServerUrlField({
  serverUrl,
  busy,
  checkingHealth,
  healthNotice,
  onServerUrlChange,
  onTestConnection,
}: Pick<SyncAuthFormProps, "serverUrl" | "busy" | "checkingHealth" | "healthNotice" | "onServerUrlChange" | "onTestConnection">) {
  const urlId = useId();
  const insecure = checkInsecureRemoteHTTP(serverUrl);
  const canTest = Boolean(onTestConnection && serverUrl.trim() && !busy && !checkingHealth);

  return (
    <div className="space-y-1.5">
      <label htmlFor={urlId} className="block text-xs font-medium text-[var(--text-secondary)]">自建后端地址</label>
      <div className="flex flex-wrap items-center gap-2">
        <input
          id={urlId}
          name="serverUrl"
          type="url"
          autoComplete="url"
          spellCheck={false}
          required
          disabled={busy}
          value={serverUrl}
          onChange={(e) => onServerUrlChange(e.target.value)}
          placeholder="https://sync.yourdomain.com 或 http://127.0.0.1:8080"
          className={`${MONO_INPUT_CLASS} min-w-0 flex-1`}
        />
        {onTestConnection && (
          <button
            type="button"
            disabled={!canTest}
            onClick={onTestConnection}
            className="tg-btn-secondary min-h-10 shrink-0 rounded-xl px-3 text-xs font-medium disabled:opacity-50"
          >
            {checkingHealth ? "测试中…" : "测试连接"}
          </button>
        )}
      </div>
      {healthNotice && (
        <p role="status" aria-live="polite" className="text-xs font-medium text-[var(--status-success-text)]">
          {healthNotice}
        </p>
      )}
      {insecure && (
        <p role="status" aria-live="polite" className="text-xs font-medium text-[var(--status-warning-text)]">
          警告：远端非本机地址使用明文 <span translate="no">HTTP</span>，强烈建议改用 <span translate="no">HTTPS</span>。
        </p>
      )}
    </div>
  );
}

function AuthFields({
  mode,
  serverUrl,
  email,
  password,
  busy,
  checkingHealth,
  healthNotice,
  onServerUrlChange,
  onEmailChange,
  onPasswordChange,
  onTestConnection,
}: Pick<
  SyncAuthFormProps,
  | "mode"
  | "serverUrl"
  | "email"
  | "password"
  | "busy"
  | "checkingHealth"
  | "healthNotice"
  | "onServerUrlChange"
  | "onEmailChange"
  | "onPasswordChange"
  | "onTestConnection"
>) {
  const emailId = useId();
  const passwordId = useId();

  return (
    <>
      <ServerUrlField
        serverUrl={serverUrl}
        busy={busy}
        checkingHealth={checkingHealth}
        healthNotice={healthNotice}
        onServerUrlChange={onServerUrlChange}
        onTestConnection={onTestConnection}
      />
      <div className="space-y-1.5">
        <label htmlFor={emailId} className="block text-xs font-medium text-[var(--text-secondary)]">邮箱</label>
        <input id={emailId} name="email" type="email" autoComplete="email" spellCheck={false} required disabled={busy} value={email} onChange={(e) => onEmailChange(e.target.value)} placeholder="name@example.com" className={INPUT_CLASS} />
      </div>
      <div className="space-y-1.5">
        <label htmlFor={passwordId} className="block text-xs font-medium text-[var(--text-secondary)]">密码（至少 8 位）</label>
        <input id={passwordId} name="password" type="password" autoComplete={mode === "register" ? "new-password" : "current-password"} minLength={8} required disabled={busy} value={password} onChange={(e) => onPasswordChange(e.target.value)} placeholder="输入账号密码" className={INPUT_CLASS} />
      </div>
    </>
  );
}

export function SyncAuthForm(props: SyncAuthFormProps) {
  const submitLabel = props.busy
    ? "连接中…"
    : props.isReauth
      ? "重新登录并恢复同步"
      : props.mode === "login"
        ? "登录并开始同步"
        : "注册并开始同步";

  return (
    <form onSubmit={(e) => void props.onSubmit(e)} className="space-y-3.5">
      {!props.isReauth && (
        <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs leading-relaxed text-[var(--text-secondary)]">
          云同步完全可选，无需账号即可纯离线使用；TickGo 不提供托管云账号，仅支持连接自建同步后端（单机导出请切至「本地备份」）。
        </div>
      )}
      <AuthModeHeader isReauth={props.isReauth} mode={props.mode} busy={props.busy} onModeChange={props.onModeChange} />
      <AuthFields
        mode={props.mode}
        serverUrl={props.serverUrl}
        email={props.email}
        password={props.password}
        busy={props.busy}
        checkingHealth={props.checkingHealth}
        healthNotice={props.healthNotice}
        onServerUrlChange={props.onServerUrlChange}
        onEmailChange={props.onEmailChange}
        onPasswordChange={props.onPasswordChange}
        onTestConnection={props.onTestConnection}
      />

      {props.err && (
        <div role="alert" aria-live="assertive" className="rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)] break-words">
          {props.err}
        </div>
      )}

      <div className="flex flex-col gap-2 pt-0.5">
        <button type="submit" disabled={props.busy} className="tg-btn-primary min-h-11 w-full rounded-xl py-2.5 text-sm font-semibold disabled:opacity-50">
          {submitLabel}
        </button>
        {props.isReauth && props.onLogout && (
          <button type="button" disabled={props.busy} onClick={() => void props.onLogout?.()} className="tg-btn-secondary min-h-10 w-full rounded-xl py-2 text-xs font-medium disabled:opacity-50">
            暂不登录，切回纯本地模式
          </button>
        )}
      </div>

      <p className="text-xs leading-relaxed text-[var(--text-tertiary)]">
        凭据仅存入本机系统钥匙串，登录后会自动合并并上传本地已有任务；退出登录仅停止云同步，不会删除本机已有任务。
      </p>
    </form>
  );
}
