import { Copy, ExternalLink, RefreshCw, RotateCcw } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { Badge, Button, Card, CardHeader, ConfirmDialog, Dialog, Field, Input, PageHeader, Skeleton, Switch } from "../components/ui";
import { api, type AuditEntry, type Settings as SettingsData, type UpdateStatus } from "../lib/api";
import { GB, dateTimeStr } from "../lib/format";
import { useApi } from "../lib/hooks";
import { cn, copyText } from "../lib/utils";

const actionNames: Record<string, string> = {
  login: "登录",
  login_failed: "登录失败",
  key_create: "新建 Key",
  key_update: "修改 Key",
  key_rotate: "重置链接",
  key_delete: "删除 Key",
  key_blocked: "Key 自动停用",
  node_update: "修改节点",
  settings_update: "修改设置",
  password_change: "修改密码",
  password_reset_cli: "命令行重设密码",
  core_restart: "重启代理",
  monthly_reset: "每月清零",
  cert_renewed: "证书更新",
  update_start: "开始更新",
  update: "程序已更新",
};

export default function Settings({ version }: { version: string }) {
  const [tab, setTab] = useState<"general" | "security" | "logs">("general");
  const tabs = [
    { id: "general", label: "常规" },
    { id: "security", label: "安全" },
    { id: "logs", label: "日志" },
  ] as const;

  return (
    <>
      <PageHeader title="设置" />
      <div className="mb-5 flex gap-1 border-b border-line">
        {tabs.map((t) => (
          <button
            key={t.id}
            onClick={() => setTab(t.id)}
            className={cn(
              "-mb-px border-b-2 px-3 pb-2.5 text-[13px] font-medium transition-colors",
              tab === t.id ? "border-accent text-fg" : "border-transparent text-fg-3 hover:text-fg-2",
            )}
          >
            {t.label}
          </button>
        ))}
      </div>
      <div className="space-y-4">
        {tab === "general" && <General version={version} />}
        {tab === "security" && <Security />}
        {tab === "logs" && <Logs />}
      </div>
    </>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 px-5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
      <span className="shrink-0 text-[13px] text-fg-2">{label}</span>
      <div className="min-w-0 text-[13px]">{children}</div>
    </div>
  );
}

function General({ version }: { version: string }) {
  const { data: s, setData } = useApi<SettingsData>("settings");
  const [label, setLabel] = useState("");
  const [pool, setPool] = useState("");
  const [day, setDay] = useState("1");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!s) return;
    setLabel(s.label);
    setPool(s.pool_bytes ? String(Math.round(s.pool_bytes / GB)) : "");
    setDay(String(s.reset_day));
  }, [s]);

  const save = async () => {
    const p = pool.trim() === "" ? 0 : Number(pool);
    const d = Number(day);
    if (Number.isNaN(p) || p < 0) return toast.error("流量总池要填数字");
    if (!Number.isInteger(d) || d < 1 || d > 28) return toast.error("清零日只能是 1-28");
    setBusy(true);
    try {
      const r = await api<SettingsData>("settings", { method: "PATCH", body: { label, pool_bytes: Math.round(p * GB), reset_day: d } });
      setData(r);
      toast.success("已保存");
    } catch (e: any) {
      toast.error(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <Card>
        <CardHeader title="流量与订阅" />
        <div className="grid gap-4 px-5 pb-5 sm:grid-cols-2 lg:grid-cols-3">
          <Field label="每月流量总池" hint="留空表示不限">
            <div className="relative">
              <Input inputMode="numeric" value={pool} onChange={(e) => setPool(e.target.value)} placeholder="不限" className="pr-12" />
              <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-[13px] text-fg-3">GB</span>
            </div>
          </Field>
          <Field label="每月清零日" hint="北京时间当天 00:00 清零">
            <div className="relative">
              <Input inputMode="numeric" value={day} onChange={(e) => setDay(e.target.value.replace(/\D/g, ""))} className="pr-10" />
              <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-[13px] text-fg-3">号</span>
            </div>
          </Field>
          <Field label="节点名称前缀" hint="订阅里显示为「前缀-Reality」等，留空则只显示协议名">
            <Input value={label} onChange={(e) => setLabel(e.target.value)} maxLength={20} />
          </Field>
        </div>
        <div className="flex justify-end border-t border-line px-5 py-3">
          <Button variant="primary" loading={busy} onClick={save} disabled={!s}>
            保存
          </Button>
        </div>
      </Card>

      <Card>
        <CardHeader title="面板信息" />
        {!s ? (
          <div className="px-5 pb-5">
            <Skeleton className="h-16 w-full" />
          </div>
        ) : (
          <div className="divide-y divide-line border-t border-line">
            <Row label="面板地址">
              <span className="flex items-center gap-2">
                <code className="truncate font-mono text-xs text-fg">{s.panel_url}</code>
                <button
                  onClick={async () => (await copyText(s.panel_url)) && toast.success("已复制")}
                  className="rounded p-1 text-fg-3 hover:bg-surface-2 hover:text-fg"
                  aria-label="复制面板地址"
                >
                  <Copy className="h-3.5 w-3.5" />
                </button>
              </span>
            </Row>
            <Row label="服务器 IP">
              <code className="font-mono text-xs">{s.host}</code>
            </Row>
          </div>
        )}
      </Card>

      <UpdateCard version={version} />
    </>
  );
}

function UpdateCard({ version }: { version: string }) {
  const { data: u, setData } = useApi<UpdateStatus>("update");
  const [checking, setChecking] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [waiting, setWaiting] = useState("");

  const check = async () => {
    setChecking(true);
    try {
      const r = await api<UpdateStatus>("update/check", { method: "POST" });
      setData(r);
      if (r.error) toast.error(r.error);
      else if (!r.available) toast.success("已经是最新版本");
    } catch (e: any) {
      toast.error(e.message);
    } finally {
      setChecking(false);
    }
  };

  const setAuto = async (auto: boolean) => {
    if (u) setData({ ...u, auto });
    try {
      await api("settings", { method: "PATCH", body: { auto_update: auto } });
      toast.success(auto ? "已开启自动更新" : "已关闭自动更新");
    } catch (e: any) {
      toast.error(e.message);
      if (u) setData({ ...u });
    }
  };

  const apply = async () => {
    const r = await api<UpdateStatus>("update/apply", { method: "POST" });
    setData(r);
    setWaiting(r.updating);
  };

  // While updating, poll until the restarted process reports the new version.
  useEffect(() => {
    if (!waiting) return;
    const started = Date.now();
    const t = setInterval(async () => {
      if (Date.now() - started > 4 * 60_000) {
        clearInterval(t);
        setWaiting("");
        toast.error("更新超时，请稍后刷新页面查看");
        return;
      }
      try {
        const r = await api<UpdateStatus>("update");
        if (r.current === waiting) {
          clearInterval(t);
          toast.success(`已更新到 ${waiting}`);
          setTimeout(() => window.location.reload(), 1000);
        } else if (!r.updating && r.error) {
          clearInterval(t);
          setWaiting("");
          setData(r);
          toast.error(r.error);
        }
      } catch {
        // The service is restarting.
      }
    }, 2000);
    return () => clearInterval(t);
  }, [waiting]);

  const busy = !!waiting || !!u?.updating;

  return (
    <Card>
      <CardHeader
        title="版本更新"
        action={
          <Button size="sm" loading={checking} disabled={busy || (u ? !u.current.startsWith("v") : true)} onClick={check}>
            检查更新
          </Button>
        }
      />
      {!u ? (
        <div className="px-5 pb-5">
          <Skeleton className="h-16 w-full" />
        </div>
      ) : (
        <div className="divide-y divide-line border-t border-line">
          <Row label="当前版本">
            <span className="flex items-center gap-2">
              <code className="font-mono text-xs">{u.current || version}</code>
              {u.available ? (
                <Badge tone="accent" dot>
                  有新版本
                </Badge>
              ) : u.latest && !u.error ? (
                <Badge tone="ok">已是最新</Badge>
              ) : null}
            </span>
          </Row>
          {u.available && (
            <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-3">
              <span className="flex items-center gap-2 text-[13px]">
                <span className="text-fg-2">新版本</span>
                <code className="font-mono text-xs">{u.latest}</code>
                {u.latest_url && (
                  <a href={u.latest_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 text-xs text-accent hover:underline">
                    更新内容 <ExternalLink className="h-3 w-3" />
                  </a>
                )}
              </span>
              {u.can_apply ? (
                <Button size="sm" variant="primary" loading={busy} onClick={() => setConfirm(true)}>
                  {busy ? "正在更新" : "立即更新"}
                </Button>
              ) : (
                <span className="text-xs text-fg-3">{u.reason}</span>
              )}
            </div>
          )}
          <div className="flex items-center justify-between gap-3 px-5 py-3">
            <span className="text-[13px] text-fg-2">
              自动更新
              <span className="ml-2 text-xs text-fg-3">{u.custom ? "自定义版本不自动更新" : `每天 ${String(u.auto_hour).padStart(2, "0")}:00（北京时间）`}</span>
            </span>
            <Switch checked={u.auto} disabled={u.custom} onCheckedChange={setAuto} aria-label="自动更新" />
          </div>
          {u.error && !busy && <p className="px-5 py-3 text-xs text-bad">{u.error}</p>}
          {!u.current.startsWith("v") && <p className="px-5 py-3 text-xs text-fg-3">{u.reason}</p>}
        </div>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={`更新到 ${u?.latest ?? ""}？`}
        desc="下载完成后服务会自动重启，代理会中断几秒。"
        confirmText="更新"
        onConfirm={apply}
      />
    </Card>
  );
}

function PasswordDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [old, setOld] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!open) return;
    setOld("");
    setPw("");
    setPw2("");
    setErr("");
  }, [open]);

  const submit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    setErr("");
    if (!old) return setErr("请输入旧密码");
    if (pw.length < 10) return setErr("新密码至少 10 位");
    if (pw !== pw2) return setErr("两次输入的新密码不一致");
    setBusy(true);
    try {
      await api("password", { method: "POST", body: { old, new: pw } });
      toast.success("密码已修改，请重新登录");
      setTimeout(() => window.location.reload(), 800);
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title="修改密码"
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>取消</Button>
          <Button variant="primary" loading={busy} onClick={() => submit()}>
            保存
          </Button>
        </>
      }
    >
      <form onSubmit={submit} className="space-y-4">
        <Field label="旧密码">
          <Input type="password" autoComplete="current-password" autoFocus value={old} onChange={(e) => setOld(e.target.value)} />
        </Field>
        <Field label="新密码" hint="至少 10 位">
          <Input type="password" autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} />
        </Field>
        <Field label="重新输入新密码">
          <Input type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
        </Field>
        {err && <p className="text-[13px] text-bad">{err}</p>}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  );
}

function Security() {
  const [pwOpen, setPwOpen] = useState(false);
  const { data: audit } = useApi<AuditEntry[]>("audit");

  return (
    <>
      <Card>
        <div className="flex items-center justify-between gap-3 px-5 py-4">
          <h3 className="text-[13px] font-medium text-fg">修改密码</h3>
          <Button size="sm" onClick={() => setPwOpen(true)}>
            修改密码
          </Button>
        </div>
      </Card>
      <PasswordDialog open={pwOpen} onOpenChange={setPwOpen} />

      <Card>
        <CardHeader title="操作记录" desc="最近 200 条" />
        {!audit ? (
          <div className="px-5 pb-5">
            <Skeleton className="h-24 w-full" />
          </div>
        ) : audit.length === 0 ? (
          <p className="px-5 pb-5 text-[13px] text-fg-3">暂无记录</p>
        ) : (
          <ul className="max-h-[420px] divide-y divide-line overflow-y-auto border-t border-line">
            {audit.map((a) => (
              <li key={a.id} className="flex items-center gap-3 px-5 py-2.5 text-[13px]">
                <span className={cn("h-1.5 w-1.5 shrink-0 rounded-full", a.action === "login_failed" ? "bg-bad" : a.action === "key_blocked" ? "bg-warn" : "bg-line-strong")} />
                <span className="w-24 shrink-0 font-medium sm:w-28">{actionNames[a.action] ?? a.action}</span>
                <span className="min-w-0 flex-1 truncate text-fg-2">{a.detail}</span>
                <span className="hidden shrink-0 font-mono text-xs text-fg-3 sm:inline">{a.ip}</span>
                <span className="shrink-0 text-xs text-fg-3 tnum">{dateTimeStr(a.ts)}</span>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  );
}

function Logs() {
  const { data, reload, loading } = useApi<{ text: string }>("logs");
  const [confirm, setConfirm] = useState(false);
  return (
    <>
      <Card>
        <CardHeader
          title="运行日志"
          desc="最近 300 行（systemd journal）"
          action={
            <div className="flex gap-2">
              <Button size="sm" onClick={() => setConfirm(true)}>
                <RotateCcw className="h-3.5 w-3.5" /> 重启代理
              </Button>
              <Button size="sm" onClick={reload} loading={loading}>
                {!loading && <RefreshCw className="h-3.5 w-3.5" />} 刷新
              </Button>
            </div>
          }
        />
        <pre className="max-h-[520px] overflow-auto border-t border-line bg-surface-2/40 px-5 py-4 font-mono text-[11.5px] leading-[1.65] whitespace-pre-wrap text-fg-2">
          {data?.text || (loading ? "加载中…" : "（空）")}
        </pre>
      </Card>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="重启代理？"
        desc="所有设备会断开 1-2 秒后自动重连。面板不受影响。"
        confirmText="重启"
        onConfirm={async () => {
          try {
            await api("core/restart", { method: "POST" });
            toast.success("代理已重启");
          } catch (e: any) {
            toast.error(e.message);
          }
        }}
      />
    </>
  );
}
