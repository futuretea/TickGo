import { useId, type FormEvent } from "react";
import { checkInsecureRemoteHTTP } from "../../lib/format";

interface SyncAuthFormProps {
  mode: "login" | "register";
  isReauth: boolean;
  serverUrl: string;
  email: string;
  password: string;
  busy: boolean;
  err: string | null;
  onModeChange: (m: "login" | "register") => void;
  onServerUrlChange: (v: string) => void;
  onEmailChange: (v: string) => void;
  onPasswordChange: (v: string) => void;
  onSubmit: (e: FormEvent) => Promise<void>;
  onLogout?: () => Promise<void>;
}

const INPUT_CLASS =
  "min-h-10 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm text-slate-900 placeholder:text-slate-500 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-400";

function AuthModeHeader({
  isReauth,
  mode,
  onModeChange,
}: {
  isReauth: boolean;
  mode: "login" | "register";
  onModeChange: (m: "login" | "register") => void;
}) {
  if (isReauth) {
    return (
      <div role="alert" aria-live="assertive" className="rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs leading-relaxed text-amber-900 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200">
        当前账号登录态已过期，请输入密码重新登录以恢复多端同步，或切换为纯本地模式。
      </div>
    );
  }
  const tabCls = (active: boolean) =>
    `min-h-9 rounded-lg py-1.5 transition-colors ${
      active
        ? "bg-white text-slate-900 shadow-xs dark:bg-slate-900 dark:text-slate-100"
        : "text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-slate-100"
    }`;
  return (
    <div className="grid grid-cols-2 rounded-xl bg-slate-100 p-1 text-xs font-medium dark:bg-slate-800">
      <button type="button" onClick={() => onModeChange("login")} aria-pressed={mode === "login"} className={tabCls(mode === "login")}>
        登录已有账号
      </button>
      <button type="button" onClick={() => onModeChange("register")} aria-pressed={mode === "register"} className={tabCls(mode === "register")}>
        注册新账号
      </button>
    </div>
  );
}

function AuthFields({
  mode,
  serverUrl,
  email,
  password,
  onServerUrlChange,
  onEmailChange,
  onPasswordChange,
}: Pick<SyncAuthFormProps, "mode" | "serverUrl" | "email" | "password" | "onServerUrlChange" | "onEmailChange" | "onPasswordChange">) {
  const urlId = useId();
  const emailId = useId();
  const passwordId = useId();
  const insecure = checkInsecureRemoteHTTP(serverUrl);

  return (
    <>
      <div className="space-y-1">
        <label htmlFor={urlId} className="block text-xs font-medium text-slate-700 dark:text-slate-300">自建后端地址</label>
        <input id={urlId} name="serverUrl" type="url" autoComplete="url" spellCheck={false} required value={serverUrl} onChange={(e) => onServerUrlChange(e.target.value)} placeholder="https://todo.yourdomain.com…" className={INPUT_CLASS} />
        {insecure && (
          <p role="status" aria-live="polite" className="text-xs font-medium text-amber-800 dark:text-amber-300">
            警告：远端非本机地址使用明文 <span translate="no">HTTP</span>，强烈建议改用 <span translate="no">HTTPS</span>。
          </p>
        )}
      </div>
      <div className="space-y-1">
        <label htmlFor={emailId} className="block text-xs font-medium text-slate-700 dark:text-slate-300">邮箱</label>
        <input id={emailId} name="email" type="email" autoComplete="email" spellCheck={false} required value={email} onChange={(e) => onEmailChange(e.target.value)} placeholder="you@example.com…" className={INPUT_CLASS} />
      </div>
      <div className="space-y-1">
        <label htmlFor={passwordId} className="block text-xs font-medium text-slate-700 dark:text-slate-300">密码（至少 8 位）</label>
        <input id={passwordId} name="password" type="password" autoComplete={mode === "register" ? "new-password" : "current-password"} minLength={8} required value={password} onChange={(e) => onPasswordChange(e.target.value)} placeholder="请输入密码…" className={INPUT_CLASS} />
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
      <AuthModeHeader isReauth={props.isReauth} mode={props.mode} onModeChange={props.onModeChange} />
      <AuthFields
        mode={props.mode}
        serverUrl={props.serverUrl}
        email={props.email}
        password={props.password}
        onServerUrlChange={props.onServerUrlChange}
        onEmailChange={props.onEmailChange}
        onPasswordChange={props.onPasswordChange}
      />

      {props.err && (
        <div role="alert" aria-live="assertive" className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-xs text-rose-800 break-words dark:border-rose-900/60 dark:bg-rose-950/50 dark:text-rose-200">
          {props.err}
        </div>
      )}

      <div className="flex flex-col gap-2">
        <button type="submit" disabled={props.busy} className="min-h-11 w-full rounded-xl bg-indigo-600 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
          {submitLabel}
        </button>
        {props.isReauth && props.onLogout && (
          <button type="button" disabled={props.busy} onClick={() => void props.onLogout?.()} className="min-h-10 w-full rounded-xl border border-slate-200 bg-white py-2 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800">
            暂不登录，切回纯本地模式
          </button>
        )}
      </div>

      <p className="text-xs text-slate-600 dark:text-slate-400">
        凭据仅存入系统安全钥匙串，登录后会自动合并并上传本地已有任务。
      </p>
    </form>
  );
}
