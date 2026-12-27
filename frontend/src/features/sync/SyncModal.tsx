import { useEffect, useState, type FormEvent } from "react";
import { CloseIcon, CloudIcon } from "../../components/Icons";
import type { Status as SyncStatus } from "../../mygo";

function checkInsecureRemoteHTTP(rawUrl: string): boolean {
  try {
    const u = new URL(rawUrl.trim());
    if (u.protocol !== "http:") return false;
    const h = u.hostname;
    return h !== "localhost" && h !== "127.0.0.1" && h !== "::1" && h !== "[::1]";
  } catch {
    return false;
  }
}

interface SyncModalProps {
  open: boolean;
  status: SyncStatus | null;
  onClose: () => void;
  onLogin: (serverUrl: string, email: string, password: string) => Promise<void>;
  onRegister: (serverUrl: string, email: string, password: string) => Promise<void>;
  onSyncNow: () => Promise<void>;
  onLogout: () => Promise<void>;
}

export function SyncModal({
  open,
  status,
  onClose,
  onLogin,
  onRegister,
  onSyncNow,
  onLogout,
}: SyncModalProps) {
  const [mode, setMode] = useState<"login" | "register">("login");
  const [serverUrl, setServerUrl] = useState(status?.serverUrl || "http://127.0.0.1:8080");
  const [email, setEmail] = useState(status?.userEmail || "");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setErr(null);
    if (status?.serverUrl) setServerUrl(status.serverUrl);
    if (status?.userEmail) setEmail(status.userEmail);
    // Sync initial fields only when the modal opens so background status events do not overwrite typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  if (!open) return null;

  const isInsecureRemote = checkInsecureRemoteHTTP(serverUrl);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      if (mode === "register") {
        await onRegister(serverUrl.trim(), email.trim(), password);
      } else {
        await onLogin(serverUrl.trim(), email.trim(), password);
      }
      setPassword("");
    } catch (e2) {
      setErr(e2 instanceof Error ? e2.message : String(e2));
    } finally {
      setBusy(false);
    }
  }

  async function handleSyncClick() {
    setBusy(true);
    setErr(null);
    try {
      await onSyncNow();
    } catch (e2) {
      setErr(e2 instanceof Error ? e2.message : String(e2));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 p-4">
      <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-5 shadow-xl dark:border-slate-800 dark:bg-slate-900">
        <div className="mb-4 flex items-center justify-between">
          <div className="flex items-center gap-2">
            <CloudIcon className="h-5 w-5 text-indigo-600 dark:text-indigo-400" />
            <h2 className="text-base font-semibold">多端云同步</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800"
            aria-label="关闭同步设置"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        {status?.loggedIn ? (
          <div className="space-y-4 text-sm">
            <div className="rounded-xl bg-slate-50 p-3.5 dark:bg-slate-950">
              <div className="flex justify-between gap-2 py-1">
                <span className="text-slate-400">账号</span>
                <span className="font-medium">{status.userEmail}</span>
              </div>
              <div className="flex justify-between gap-2 py-1">
                <span className="text-slate-400">服务器</span>
                <span className="truncate font-mono text-xs">{status.serverUrl}</span>
              </div>
              <div className="flex justify-between gap-2 py-1">
                <span className="text-slate-400">状态</span>
                <span className="font-medium">
                  {status.state === "syncing"
                    ? "同步中..."
                    : status.state === "offline"
                      ? "离线（已排队）"
                      : status.state === "auth_expired"
                        ? "登录已过期，请重新登录"
                        : status.state === "error"
                          ? "同步异常"
                          : "已连接"}
                </span>
              </div>
              <div className="flex justify-between gap-2 py-1">
                <span className="text-slate-400">待推送变更</span>
                <span className="tabular-nums">{status.pendingCount} 条</span>
              </div>
              {status.lastSyncAtMs > 0 && (
                <div className="flex justify-between gap-2 py-1">
                  <span className="text-slate-400">上次同步</span>
                  <span className="text-xs text-slate-500">
                    {new Date(status.lastSyncAtMs).toLocaleTimeString("zh-CN")}
                  </span>
                </div>
              )}
            </div>

            {status.insecureHttpWarning && (
              <p className="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-950/60 dark:text-amber-300">
                当前连接使用明文 HTTP，公网部署建议通过 Caddy / Nginx 启用 HTTPS。
              </p>
            )}
            {(status.lastError || err) && (
              <p className="rounded-lg bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:bg-rose-950/60 dark:text-rose-300">
                {err || status.lastError}
              </p>
            )}

            <div className="flex items-center justify-between gap-2">
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleSyncClick()}
                className="flex-1 rounded-xl bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
              >
                {busy ? "同步中..." : "立即同步"}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  await onLogout();
                  setBusy(false);
                }}
                className="rounded-xl border border-slate-200 px-4 py-2 text-sm text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
              >
                退出登录
              </button>
            </div>
            <p className="text-xs text-slate-400">
              退出登录仅移除系统钥匙串中的凭据，不会删除本地任务数据。
            </p>
          </div>
        ) : (
          <form onSubmit={handleSubmit} className="space-y-3 text-sm">
            <div className="grid grid-cols-2 rounded-lg bg-slate-100 p-1 text-xs font-medium dark:bg-slate-800">
              <button
                type="button"
                onClick={() => setMode("login")}
                className={`rounded-md py-1.5 ${
                  mode === "login" ? "bg-white shadow-xs dark:bg-slate-900" : "text-slate-500"
                }`}
              >
                登录已有账号
              </button>
              <button
                type="button"
                onClick={() => setMode("register")}
                className={`rounded-md py-1.5 ${
                  mode === "register" ? "bg-white shadow-xs dark:bg-slate-900" : "text-slate-500"
                }`}
              >
                注册新账号
              </button>
            </div>

            <label className="block space-y-1">
              <span className="text-xs text-slate-400">自建后端地址</span>
              <input
                type="url"
                required
                value={serverUrl}
                onChange={(e) => setServerUrl(e.target.value)}
                placeholder="https://sync.example.com"
                className="w-full rounded-lg border border-slate-200 bg-transparent px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
              />
            </label>

            {isInsecureRemote && (
              <p className="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-950/60 dark:text-amber-300">
                检测到非本机 HTTP 地址，建议改用 HTTPS 以保护凭据传输。
              </p>
            )}

            <label className="block space-y-1">
              <span className="text-xs text-slate-400">邮箱</span>
              <input
                type="email"
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="you@example.com"
                className="w-full rounded-lg border border-slate-200 bg-transparent px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
              />
            </label>

            <label className="block space-y-1">
              <span className="text-xs text-slate-400">密码（至少 8 位）</span>
              <input
                type="password"
                required
                minLength={8}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full rounded-lg border border-slate-200 bg-transparent px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
              />
            </label>

            {err && (
              <p className="rounded-lg bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:bg-rose-950/60 dark:text-rose-300">
                {err}
              </p>
            )}

            <button
              type="submit"
              disabled={busy}
              className="w-full rounded-xl bg-indigo-600 py-2.5 text-sm font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
            >
              {busy ? "连接中..." : mode === "register" ? "注册并开始同步" : "登录并开始同步"}
            </button>

            <p className="text-xs text-slate-400">
              凭据仅存入系统 Keychain/Keystore，登录后会自动合并并上传本地已有任务。
            </p>
          </form>
        )}
      </div>
    </div>
  );
}
