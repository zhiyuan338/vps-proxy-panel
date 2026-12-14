import { CalendarDays, Copy, KeyRound, MoreHorizontal, Pause, Pencil, Play, Plus, QrCode, RefreshCw, Trash2 } from "lucide-react";
import QRCode from "qrcode";
import { useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  Badge,
  Button,
  Card,
  ConfirmDialog,
  Dialog,
  Empty,
  Field,
  Input,
  Menu,
  MenuContent,
  MenuItem,
  MenuSeparator,
  MenuTrigger,
  PageHeader,
  Progress,
  Skeleton,
  Tip,
} from "../components/ui";
import { api, type Key } from "../lib/api";
import { GB, bytes, dateStr, daysLeft, pct, relTime } from "../lib/format";
import { useApi } from "../lib/hooks";
import { copyText } from "../lib/utils";

function status(k: Key): { tone: "ok" | "warn" | "bad" | "neutral"; label: string } {
  if (!k.enabled) return { tone: "neutral", label: "已停用" };
  if (k.blocked === "expired") return { tone: "bad", label: "已到期" };
  if (k.blocked === "limit") return { tone: "bad", label: "流量用完" };
  if (k.blocked === "pool") return { tone: "warn", label: "总池用完" };
  if (k.expire_at && daysLeft(k.expire_at) <= 7) return { tone: "warn", label: `${daysLeft(k.expire_at)} 天后到期` };
  return { tone: "ok", label: "正常" };
}

export default function Keys() {
  const { data: keys, reload } = useApi<Key[]>("keys", 10000);
  const [editing, setEditing] = useState<Key | "new" | null>(null);
  const [sharing, setSharing] = useState<Key | null>(null);
  const [confirm, setConfirm] = useState<{ kind: "delete" | "rotate"; key: Key } | null>(null);

  const toggle = async (k: Key) => {
    try {
      await api(`keys/${k.id}`, { method: "PATCH", body: { enabled: !k.enabled } });
      toast.success(k.enabled ? `已停用「${k.name}」` : `已启用「${k.name}」`);
      reload();
    } catch (e: any) {
      toast.error(e.message);
    }
  };

  const copy = async (k: Key) => {
    if (await copyText(k.sub_url)) toast.success("订阅链接已复制");
  };

  const actions = (k: Key) => ({
    onShare: () => setSharing(k),
    onCopy: () => copy(k),
    onEdit: () => setEditing(k),
    onToggle: () => toggle(k),
    onRotate: () => setConfirm({ kind: "rotate", key: k }),
    onDelete: () => setConfirm({ kind: "delete", key: k }),
  });

  return (
    <>
      <PageHeader
        title="订阅 Key"
        desc="每个 Key 是一条独立的订阅链接，可以单独限流量、设到期时间"
        action={
          <Button variant="primary" onClick={() => setEditing("new")}>
            <Plus className="h-4 w-4" /> 新建 Key
          </Button>
        }
      />

      {!keys ? (
        <Card className="space-y-3 p-5">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-12 w-full" />
          ))}
        </Card>
      ) : keys.length === 0 ? (
        <Card>
          <Empty
            icon={<KeyRound />}
            title="还没有 Key"
            desc="新建一个 Key，把订阅链接导入到客户端就能用了"
            action={
              <Button variant="primary" onClick={() => setEditing("new")}>
                <Plus className="h-4 w-4" /> 新建 Key
              </Button>
            }
          />
        </Card>
      ) : (
        <>
          {/* desktop table */}
          <Card className="hidden overflow-hidden md:block">
            <table className="w-full text-[13px]">
              <thead>
                <tr className="border-b border-line bg-surface-2/50 text-left text-xs text-fg-3">
                  <th className="py-2.5 pr-3 pl-5 font-medium">名称</th>
                  <th className="px-3 py-2.5 font-medium">本月用量</th>
                  <th className="px-3 py-2.5 font-medium">到期</th>
                  <th className="px-3 py-2.5 font-medium">最近使用</th>
                  <th className="w-[120px] py-2.5 pr-4 pl-3" />
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {keys.map((k) => (
                  <KeyRow key={k.id} k={k} {...actions(k)} />
                ))}
              </tbody>
            </table>
          </Card>

          {/* phone cards */}
          <div className="space-y-3 md:hidden">
            {keys.map((k) => (
              <KeyCard key={k.id} k={k} {...actions(k)} />
            ))}
          </div>
        </>
      )}

      <KeyDialog
        target={editing}
        onClose={() => setEditing(null)}
        onSaved={(k, created) => {
          setEditing(null);
          reload();
          if (created) setSharing(k);
        }}
      />
      <ShareDialog k={sharing} onClose={() => setSharing(null)} />
      <ConfirmDialog
        open={confirm?.kind === "delete"}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={`删除「${confirm?.key.name}」？`}
        desc="订阅链接会立即失效，使用这个 Key 的设备将断开。已统计的流量会保留在总量里。此操作无法撤销。"
        confirmText="删除"
        danger
        onConfirm={async () => {
          try {
            await api(`keys/${confirm!.key.id}`, { method: "DELETE" });
            toast.success("已删除");
            reload();
          } catch (e: any) {
            toast.error(e.message);
          }
        }}
      />
      <ConfirmDialog
        open={confirm?.kind === "rotate"}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={`重置「${confirm?.key.name}」的链接？`}
        desc="会生成新的订阅链接和节点密码，旧链接立即失效。适合链接泄露时使用，设备需要重新导入。"
        confirmText="重置"
        onConfirm={async () => {
          try {
            const k = await api<Key>(`keys/${confirm!.key.id}/rotate`, { method: "POST" });
            toast.success("已生成新链接");
            reload();
            setSharing(k);
          } catch (e: any) {
            toast.error(e.message);
          }
        }}
      />
    </>
  );
}

type Actions = {
  onShare: () => void;
  onCopy: () => void;
  onEdit: () => void;
  onToggle: () => void;
  onRotate: () => void;
  onDelete: () => void;
};

function Usage({ k }: { k: Key }) {
  const used = k.up + k.down;
  return (
    <div className="min-w-[150px]">
      <div className="mb-1.5 flex justify-between text-xs tnum">
        <span className="font-medium text-fg">{bytes(used)}</span>
        <span className="text-fg-3">{k.limit_bytes ? `/ ${bytes(k.limit_bytes, 0)}` : "不限量"}</span>
      </div>
      {k.limit_bytes > 0 ? <Progress value={pct(used, k.limit_bytes)} /> : <div className="h-1.5 rounded-full bg-surface-2" />}
    </div>
  );
}

function Expire({ k }: { k: Key }) {
  if (!k.expire_at) return <span className="text-fg-3">长期</span>;
  const d = daysLeft(k.expire_at);
  return (
    <span className={d <= 0 ? "text-bad" : d <= 7 ? "text-warn" : "text-fg-2"}>
      {dateStr(k.expire_at)}
      <span className="ml-1 text-xs text-fg-3">{d > 0 ? `（${d} 天）` : ""}</span>
    </span>
  );
}

function KeyMenu({ k, onEdit, onToggle, onRotate, onDelete }: { k: Key } & Actions) {
  return (
    <Menu>
      <MenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label="更多操作">
          <MoreHorizontal className="h-4 w-4" />
        </Button>
      </MenuTrigger>
      <MenuContent>
        <MenuItem icon={<Pencil />} onSelect={onEdit}>
          编辑
        </MenuItem>
        <MenuItem icon={k.enabled ? <Pause /> : <Play />} onSelect={onToggle}>
          {k.enabled ? "停用" : "启用"}
        </MenuItem>
        <MenuItem icon={<RefreshCw />} onSelect={onRotate}>
          重置链接
        </MenuItem>
        <MenuSeparator />
        <MenuItem icon={<Trash2 />} danger onSelect={onDelete}>
          删除
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}

function KeyRow({ k, ...a }: { k: Key } & Actions) {
  const st = status(k);
  return (
    <tr className="group transition-colors hover:bg-surface-2/40">
      <td className="py-3 pr-3 pl-5">
        <div className="flex items-center gap-2.5">
          <span className="font-medium">{k.name}{k.pool_exempt && "（不计总池）"}</span>
          <Badge tone={st.tone} dot>
            {st.label}
          </Badge>
          {k.online > 0 && <Badge tone="accent">{k.online} 台在线</Badge>}
        </div>
      </td>
      <td className="px-3 py-3">
        <Usage k={k} />
      </td>
      <td className="px-3 py-3 whitespace-nowrap">
        <Expire k={k} />
      </td>
      <td className="px-3 py-3 whitespace-nowrap text-fg-2">{k.online > 0 ? <span className="text-ok">在线</span> : relTime(k.last_seen)}</td>
      <td className="py-3 pr-4 pl-3">
        <div className="flex justify-end gap-0.5">
          <Tip content="导入订阅">
            <Button variant="ghost" size="icon" onClick={a.onShare} aria-label="导入订阅">
              <QrCode className="h-4 w-4" />
            </Button>
          </Tip>
          <Tip content="复制订阅链接">
            <Button variant="ghost" size="icon" onClick={a.onCopy} aria-label="复制">
              <Copy className="h-4 w-4" />
            </Button>
          </Tip>
          <KeyMenu k={k} {...a} />
        </div>
      </td>
    </tr>
  );
}

function KeyCard({ k, ...a }: { k: Key } & Actions) {
  const st = status(k);
  return (
    <Card className="p-4">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate text-[15px] font-medium">{k.name}{k.pool_exempt && "（不计总池）"}</div>
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            <Badge tone={st.tone} dot>
              {st.label}
            </Badge>
            {k.online > 0 && <Badge tone="accent">{k.online} 台在线</Badge>}
          </div>
        </div>
        <KeyMenu k={k} {...a} />
      </div>
      <div className="mt-4">
        <Usage k={k} />
      </div>
      <div className="mt-3 flex items-center justify-between text-xs text-fg-3">
        <span className="inline-flex items-center gap-1">
          <CalendarDays className="h-3.5 w-3.5" />
          <Expire k={k} />
        </span>
        <span>{k.online > 0 ? "正在使用" : relTime(k.last_seen)}</span>
      </div>
      <div className="mt-4 grid grid-cols-2 gap-2">
        <Button onClick={a.onShare}>
          <QrCode className="h-4 w-4" /> 导入订阅
        </Button>
        <Button onClick={a.onCopy}>
          <Copy className="h-4 w-4" /> 复制链接
        </Button>
      </div>
    </Card>
  );
}

// ---------- create / edit ----------

function toDateInput(unix: number) {
  return unix ? dateStr(unix) : "";
}

function fromDateInput(s: string): number {
  if (!s) return 0;
  const [y, m, d] = s.split("-").map(Number);
  // Valid through the end of the chosen day, local time.
  return Math.floor(new Date(y, m - 1, d, 23, 59, 59).getTime() / 1000);
}

function KeyDialog({ target, onClose, onSaved }: { target: Key | "new" | null; onClose: () => void; onSaved: (k: Key, created: boolean) => void }) {
  const isNew = target === "new";
  const k = target && target !== "new" ? target : null;
  const [name, setName] = useState("");
  const [limit, setLimit] = useState("");
  const [expire, setExpire] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!target) return;
    setName(k?.name ?? "");
    setLimit(k?.limit_bytes ? String(Math.round((k.limit_bytes / GB) * 100) / 100) : "");
    setExpire(toDateInput(k?.expire_at ?? 0));
    setErr("");
  }, [target]); // eslint-disable-line react-hooks/exhaustive-deps

  const presets = useMemo(
    () => [
      { label: "1 个月", days: 31 },
      { label: "3 个月", days: 92 },
      { label: "1 年", days: 366 },
    ],
    [],
  );

  const save = async () => {
    const l = limit.trim() === "" ? 0 : Number(limit);
    if (!name.trim()) return setErr("请填写名称");
    if (Number.isNaN(l) || l < 0) return setErr("流量上限要填数字");
    setBusy(true);
    try {
      const body = { name: name.trim(), limit_bytes: Math.round(l * GB), expire_at: fromDateInput(expire) };
      const saved = isNew ? await api<Key>("keys", { method: "POST", body }) : await api<Key>(`keys/${k!.id}`, { method: "PATCH", body });
      toast.success(isNew ? "已创建" : "已保存");
      onSaved(saved, isNew);
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={!!target}
      onOpenChange={(o) => !o && onClose()}
      title={isNew ? "新建 Key" : "编辑 Key"}
      desc={isNew ? "建议一台设备或一个人一个 Key，方便单独统计和停用" : undefined}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={busy} onClick={save}>
            {isNew ? "创建" : "保存"}
          </Button>
        </>
      }
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <Field label="名称">
          <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="例如：妈妈的手机" maxLength={40} />
        </Field>
        <Field label="每月流量上限" hint="留空表示不限（仍受流量总池约束）">
          <div className="relative">
            <Input inputMode="decimal" value={limit} onChange={(e) => setLimit(e.target.value)} placeholder="不限" className="pr-12" />
            <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-[13px] text-fg-3">GB</span>
          </div>
        </Field>
        <Field label="到期日期" hint="留空表示长期有效；到期当天 23:59 后停用">
          <div className="flex gap-2">
            <Input type="date" value={expire} onChange={(e) => setExpire(e.target.value)} className="flex-1" />
            {expire && (
              <Button type="button" variant="ghost" onClick={() => setExpire("")}>
                清除
              </Button>
            )}
          </div>
          <div className="mt-2 flex gap-1.5">
            {presets.map((p) => (
              <button
                key={p.label}
                type="button"
                onClick={() => setExpire(dateStr(Date.now() / 1000 + p.days * 86400))}
                className="rounded-md border border-line px-2 py-1 text-xs text-fg-2 hover:border-line-strong hover:text-fg"
              >
                {p.label}
              </button>
            ))}
          </div>
        </Field>
        {err && <p className="text-[13px] text-bad">{err}</p>}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  );
}

// ---------- share ----------

function b64(s: string) {
  return btoa(unescape(encodeURIComponent(s)));
}

function ShareDialog({ k, onClose }: { k: Key | null; onClose: () => void }) {
  const [svg, setSvg] = useState("");
  useEffect(() => {
    if (!k) return;
    QRCode.toString(k.sub_url, { type: "svg", margin: 1, errorCorrectionLevel: "M", color: { dark: "#18181b", light: "#ffffff" } }).then(setSvg);
  }, [k]);
  if (!k) return <Dialog open={false} onOpenChange={() => {}} title="" />;

  const name = encodeURIComponent(k.name);
  const url = encodeURIComponent(k.sub_url);
  const apps = [
    { label: "Clash / mihomo", href: `clash://install-config?url=${encodeURIComponent(k.sub_url + "?format=clash")}&name=${name}` },
    { label: "Shadowrocket", href: `shadowrocket://add/sub://${b64(k.sub_url)}?remark=${name}` },
    { label: "sing-box", href: `sing-box://import-remote-profile?url=${url}#${name}` },
  ];

  return (
    <Dialog open={!!k} onOpenChange={(o) => !o && onClose()} title={`「${k.name}」的订阅`} desc="用客户端扫码或复制链接导入，客户端会自动识别格式" wide>
      <div className="flex flex-col items-center gap-5 sm:flex-row sm:items-start">
        <div className="shrink-0 rounded-xl border border-line bg-white p-2.5">
          <div className="h-44 w-44 [&_svg]:h-full [&_svg]:w-full" dangerouslySetInnerHTML={{ __html: svg }} />
        </div>
        <div className="w-full min-w-0 space-y-4">
          <div>
            <div className="mb-1.5 text-xs font-medium text-fg-2">订阅链接</div>
            <div className="flex gap-2">
              <code className="min-w-0 flex-1 truncate rounded-lg border border-line bg-surface-2 px-3 py-2 font-mono text-xs leading-5 text-fg-2">{k.sub_url}</code>
              <Button
                size="icon"
                className="h-9 w-9"
                onClick={async () => (await copyText(k.sub_url)) && toast.success("已复制")}
                aria-label="复制"
              >
                <Copy className="h-4 w-4" />
              </Button>
            </div>
          </div>
          <div>
            <div className="mb-1.5 text-xs font-medium text-fg-2">一键导入</div>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              {apps.map((a) => (
                <a
                  key={a.label}
                  href={a.href}
                  className="flex h-9 items-center justify-center rounded-lg border border-line bg-surface text-[13px] font-medium shadow-card hover:border-line-strong hover:bg-surface-2"
                >
                  {a.label}
                </a>
              ))}
            </div>
          </div>
        </div>
      </div>
    </Dialog>
  );
}
