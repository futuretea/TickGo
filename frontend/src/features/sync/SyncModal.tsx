import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import type { Status as SyncStatus } from "../../generated/mygo";
import { CloseIcon, CloudIcon } from "../../components/Icons";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import { formatSyncError } from "../../lib/errors";
import { SyncAuthForm } from "./SyncAuthForm";
import { SyncStatusPanel } from "./SyncStatusPanel";

interface SyncModalProps {
  open: boolean;
  status: SyncStatus | null;
  onClose: () => void;
  onLogin: (serverUrl: string, email: string, password: string) => Promise<void>;
  onRegister: (serverUrl: string, email: string, password: string) => Promise<void>;
  onSyncNow: () => Promise<void>;
  onLogout: () => Promise<void>;
}

function useSyncModalActions(
  props: SyncModalProps,
  state: { mode: "login" | "register"; isAuthExpired: boolean; serverUrl: string; email: string; password: string },
  setters: { setBusy: (b: boolean) => void; setErr: (e: string | null) => void; setPassword: (p: string) => void },
  busy: boolean
) {
  const runBusy = async (fallbackMsg: string, fn: () => Promise<void>) => {
    if (busy) return;
    setters.setBusy(true);
    setters.setErr(null);
    try {
      await fn();
    } catch (e) {
      setters.setErr(formatSyncError(e, fallbackMsg));
    } finally {
      setters.setBusy(false);
    }
  };

  const handleAuth = async (e: FormEvent) => {
    e.preventDefault();
    await runBusy("操作失败，请检查服务器地址、邮箱与密码后重试。", async () => {
      if (state.mode === "login" || state.isAuthExpired) {
        await props.onLogin(state.serverUrl.trim(), state.email.trim(), state.password);
      } else {
        await props.onRegister(state.serverUrl.trim(), state.email.trim(), state.password);
      }
      setters.setPassword("");
    });
  };

  const handleSync = () => runBusy("同步失败，请检查网络连接后重试。", () => props.onSyncNow());
  const handleLogout = () =>
    runBusy("退出登录失败，请稍后重试。", async () => {
      await props.onLogout();
      setters.setPassword("");
    });

  return { handleAuth, handleSync, handleLogout };
}

function ModalHeader({ titleId, disabled, onClose }: { titleId: string; disabled: boolean; onClose: () => void }) {
  return (
    <div className="mb-4 flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--accent-soft)] text-[var(--accent-text)]">
          <CloudIcon className="h-4.5 w-4.5" />
        </span>
        <h2 id={titleId} className="truncate text-[15px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">
          多端云同步
        </h2>
      </div>
      <button type="button" disabled={disabled} onClick={onClose} aria-label="关闭同步设置" className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50">
        <CloseIcon className="h-4 w-4" />
      </button>
    </div>
  );
}

function useResetAuthModeOnOpen(
  open: boolean,
  mode: "login" | "register",
  setMode: (m: "login" | "register") => void
) {
  const [prevOpen, setPrevOpen] = useState(open);
  if (open !== prevOpen) {
    setPrevOpen(open);
    if (open && mode !== "login") setMode("login");
  }
}

export interface SyncSettingsContentProps {
  active: boolean;
  status: SyncStatus | null;
  onLogin: (serverUrl: string, email: string, password: string) => Promise<void>;
  onRegister: (serverUrl: string, email: string, password: string) => Promise<void>;
  onSyncNow: () => Promise<void>;
  onLogout: () => Promise<void>;
  onBusyChange?: (busy: boolean) => void;
}

export function SyncSettingsContent(props: SyncSettingsContentProps) {
  const { active, status, onBusyChange } = props;
  const [mode, setMode] = useState<"login" | "register">("login");
  useResetAuthModeOnOpen(active, mode, setMode);
  const [serverUrl, setServerUrl] = useState(status?.serverUrl || "http://127.0.0.1:8080");
  const [email, setEmail] = useState(status?.userEmail || "");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const onBusyChangeRef = useRef(onBusyChange);
  onBusyChangeRef.current = onBusyChange;

  useEffect(() => {
    onBusyChange?.(active && busy);
  }, [active, busy, onBusyChange]);

  useEffect(() => () => { onBusyChangeRef.current?.(false); }, []);

  useEffect(() => {
    setPassword("");
    setErr(null);
    if (active) {
      setMode("login");
      if (status?.serverUrl) setServerUrl(status.serverUrl);
      if (status?.userEmail) setEmail(status.userEmail);
    }
  }, [active, status?.serverUrl, status?.userEmail]);

  const isAuthExpired = Boolean(status?.loggedIn && status.state === "auth_expired");
  const actions = useSyncModalActions(
    { ...props, open: active, onClose: () => {} },
    { mode, isAuthExpired, serverUrl, email, password },
    { setBusy, setErr, setPassword },
    busy
  );

  if (status?.loggedIn && !isAuthExpired) {
    return <SyncStatusPanel status={status} busy={busy} err={err} onSyncNow={actions.handleSync} onLogout={actions.handleLogout} />;
  }
  return (
    <SyncAuthForm
      mode={mode}
      isReauth={isAuthExpired}
      serverUrl={serverUrl}
      email={email}
      password={password}
      busy={busy}
      err={err}
      onModeChange={(m) => { setMode(m); setErr(null); }}
      onServerUrlChange={setServerUrl}
      onEmailChange={setEmail}
      onPasswordChange={setPassword}
      onSubmit={actions.handleAuth}
      onLogout={isAuthExpired ? actions.handleLogout : undefined}
    />
  );
}

export function SyncModal(props: SyncModalProps) {
  const { open, onClose } = props;
  const [busy, setBusy] = useState(false);
  const titleId = useId();
  const dialogRef = useDialogA11y(open, onClose, undefined, busy);

  if (!open) return null;

  return (
    <div className="tg-scrim-enter safe-p-modal fixed inset-0 z-[var(--z-modal)] flex items-center justify-center bg-[var(--bg-scrim)] px-4 backdrop-blur-[2px]" onClick={(e) => { if (e.target === e.currentTarget && !busy) onClose(); }}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1} className="tg-dialog-enter max-h-[90dvh] w-full max-w-md overflow-y-auto overscroll-contain rounded-2xl border border-[var(--border-default)] bg-[var(--bg-floating)] p-5 shadow-[var(--shadow-floating)]">
        <ModalHeader titleId={titleId} disabled={busy} onClose={onClose} />
        <SyncSettingsContent
          active={open}
          status={props.status}
          onLogin={props.onLogin}
          onRegister={props.onRegister}
          onSyncNow={props.onSyncNow}
          onLogout={props.onLogout}
          onBusyChange={setBusy}
        />
      </div>
    </div>
  );
}
