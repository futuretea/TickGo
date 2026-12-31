import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { AppService, type HealthResponse, type Status as SyncStatus } from "../../generated/mygo";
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
  setters: { setBusy: (b: boolean) => void; setErr: (e: string | null) => void; setPassword: (p: string) => void; onStartAction?: () => void },
  busy: boolean
) {
  const runBusy = async (fallbackMsg: string, fn: () => Promise<void>) => {
    if (busy) return;
    setters.onStartAction?.();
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
  checkServerHealth?: (rawUrl: string) => Promise<HealthResponse>;
  onLogin: (serverUrl: string, email: string, password: string) => Promise<void>;
  onRegister: (serverUrl: string, email: string, password: string) => Promise<void>;
  onSyncNow: () => Promise<void>;
  onLogout: () => Promise<void>;
  onBusyChange?: (busy: boolean) => void;
}

function useServerHealthCheck(
  checkServerHealth: (rawUrl: string) => Promise<HealthResponse>,
  setErr: (e: string | null) => void
) {
  const [checkingHealth, setCheckingHealth] = useState(false);
  const [healthNotice, setHealthNotice] = useState<string | null>(null);
  const seqRef = useRef(0);
  const inFlightRef = useRef(false);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      inFlightRef.current = false;
    };
  }, []);

  const resetHealth = () => {
    seqRef.current += 1;
    inFlightRef.current = false;
    setCheckingHealth(false);
    setHealthNotice(null);
  };

  const testConnection = async (rawUrl: string, busy: boolean) => {
    const trimmed = rawUrl.trim();
    if (!trimmed || busy || inFlightRef.current) return;
    inFlightRef.current = true;
    const seq = ++seqRef.current;
    setCheckingHealth(true);
    setErr(null);
    setHealthNotice(null);
    try {
      const res = await checkServerHealth(trimmed);
      if (!mountedRef.current || seqRef.current !== seq) return;
      const verSuffix = res.version ? ` · 版本 ${res.version}` : "";
      setHealthNotice(`自建后端连接正常（状态：${res.status || "ok"}${verSuffix}）`);
    } catch (e) {
      if (!mountedRef.current || seqRef.current !== seq) return;
      setErr(formatSyncError(e, "连接测试失败，请检查后端地址与服务是否已启动。"));
    } finally {
      if (seqRef.current === seq) {
        inFlightRef.current = false;
        if (mountedRef.current) setCheckingHealth(false);
      }
    }
  };

  return { checkingHealth, healthNotice, resetHealth, testConnection };
}

export function SyncSettingsContent(props: SyncSettingsContentProps) {
  const { active, status, onBusyChange, checkServerHealth = AppService.checkServerHealth } = props;
  const [mode, setMode] = useState<"login" | "register">("login");
  useResetAuthModeOnOpen(active, mode, setMode);
  const [serverUrl, setServerUrl] = useState(status?.serverUrl || "");
  const [email, setEmail] = useState(status?.userEmail || "");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const health = useServerHealthCheck(checkServerHealth, setErr);
  const formBusy = busy || health.checkingHealth;
  const onBusyChangeRef = useRef(onBusyChange);
  onBusyChangeRef.current = onBusyChange;

  useEffect(() => {
    onBusyChange?.(active && formBusy);
  }, [active, formBusy, onBusyChange]);

  useEffect(() => () => { onBusyChangeRef.current?.(false); }, []);

  useEffect(() => {
    health.resetHealth();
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
    { setBusy, setErr, setPassword, onStartAction: health.resetHealth },
    formBusy
  );

  if (status?.loggedIn && !isAuthExpired) {
    return <SyncStatusPanel status={status} busy={formBusy} err={err} onSyncNow={actions.handleSync} onLogout={actions.handleLogout} />;
  }
  return (
    <SyncAuthForm
      mode={mode}
      isReauth={isAuthExpired}
      serverUrl={serverUrl}
      email={email}
      password={password}
      busy={formBusy}
      checkingHealth={health.checkingHealth}
      healthNotice={health.healthNotice}
      err={err}
      onModeChange={(m) => { health.resetHealth(); setMode(m); setErr(null); }}
      onServerUrlChange={(v) => { health.resetHealth(); setServerUrl(v); }}
      onEmailChange={setEmail}
      onPasswordChange={setPassword}
      onTestConnection={() => void health.testConnection(serverUrl, busy)}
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
