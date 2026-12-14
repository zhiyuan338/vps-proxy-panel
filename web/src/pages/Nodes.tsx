import { Info, Pencil } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { Badge, Button, Card, Dialog, Field, Input, PageHeader, Skeleton, Switch } from "../components/ui";
import { api, type Node } from "../lib/api";
import { useApi } from "../lib/hooks";
import { cn } from "../lib/utils";

const hints: Record<string, string> = {
  reality: "最稳定，伪装成访问正常网站，首选",
  hy2: "基于 QUIC，丢包高的晚高峰通常更快",
  tuic: "基于 QUIC 的备用协议",
  anytls: "TLS 流量，备用",
  vmess: "兼容老客户端，无加密传输层，最后备用",
};

export default function Nodes() {
  const { data: nodes, reload } = useApi<Node[]>("nodes");
  const [editing, setEditing] = useState<Node | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const toggle = async (n: Node, enabled: boolean) => {
    setBusy(n.id);
    try {
      await api(`nodes/${n.id}`, { method: "PATCH", body: { enabled } });
      toast.success(`${n.name} 已${enabled ? "启用" : "停用"}`);
      reload();
    } catch (e: any) {
      toast.error(e.message);
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <PageHeader title="节点" />

      <div className="mb-4 flex gap-2.5 rounded-xl border border-line bg-accent-soft/50 px-4 py-3 text-[13px] text-fg-2">
        <Info className="mt-0.5 h-4 w-4 shrink-0 text-accent" />
        <span>改端口或启停节点后，客户端需要「更新订阅」才会生效。改端口前请确认云服务商的防火墙已放行新端口。</span>
      </div>

      <div className="grid gap-3 md:grid-cols-2 md:gap-4">
        {!nodes
          ? [0, 1, 2, 3].map((i) => (
              <Card key={i} className="p-5">
                <Skeleton className="h-5 w-32" />
                <Skeleton className="mt-3 h-4 w-48" />
              </Card>
            ))
          : nodes.map((n, i) => (
              <Card key={n.id} className={cn("p-5 transition-opacity", !n.enabled && "opacity-60")}>
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="grid h-6 w-6 place-items-center rounded-md bg-surface-2 text-xs font-semibold text-fg-2 tnum">{i + 1}</span>
                      <span className="text-[15px] font-semibold">{n.name}</span>
                    </div>
                    <p className="mt-1.5 text-[13px] text-fg-2">{n.protocol}</p>
                  </div>
                  <Switch checked={n.enabled} disabled={busy === n.id} onCheckedChange={(v) => toggle(n, v)} aria-label={`启用 ${n.name}`} />
                </div>
                <div className="mt-4 flex flex-wrap items-center gap-2">
                  <Badge tone="neutral">
                    <span className="font-mono">
                      {n.network} {n.port}
                    </span>
                  </Badge>
                  {n.sni && (
                    <Badge tone="neutral">
                      SNI <span className="font-mono">{n.sni}</span>
                    </Badge>
                  )}
                </div>
                <div className="mt-4 flex items-center justify-between gap-3 border-t border-line pt-3">
                  <span className="text-xs text-fg-3">{hints[n.id]}</span>
                  <Button size="sm" variant="ghost" onClick={() => setEditing(n)}>
                    <Pencil className="h-3.5 w-3.5" /> 修改
                  </Button>
                </div>
              </Card>
            ))}
      </div>

      <NodeDialog node={editing} onClose={() => setEditing(null)} onSaved={reload} />
    </>
  );
}

function NodeDialog({ node, onClose, onSaved }: { node: Node | null; onClose: () => void; onSaved: () => void }) {
  const [port, setPort] = useState("");
  const [sni, setSni] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!node) return;
    setPort(String(node.port));
    setSni(node.sni);
    setErr("");
  }, [node]);

  const save = async () => {
    if (!node) return;
    const p = Number(port);
    if (!Number.isInteger(p) || p < 1 || p > 65535) return setErr("端口范围 1-65535");
    const body: Record<string, unknown> = {};
    if (p !== node.port) body.port = p;
    if (node.id === "reality" && sni.trim() !== node.sni) body.sni = sni.trim();
    if (Object.keys(body).length === 0) return onClose();
    setBusy(true);
    try {
      await api(`nodes/${node.id}`, { method: "PATCH", body });
      toast.success("已保存，记得让设备更新订阅");
      onSaved();
      onClose();
    } catch (e: any) {
      setErr(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={!!node}
      onOpenChange={(o) => !o && onClose()}
      title={`修改 ${node?.name ?? ""}`}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={busy} onClick={save}>
            保存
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
        <Field label={`端口（${node?.network}）`} hint="建议使用 10000 以上的端口">
          <Input inputMode="numeric" value={port} onChange={(e) => setPort(e.target.value.replace(/\D/g, ""))} className="font-mono" />
        </Field>
        {node?.id === "reality" && (
          <Field label="伪装域名（SNI）" hint="需要是支持 TLS 1.3 的大网站，例如 www.apple.com、www.microsoft.com">
            <Input value={sni} onChange={(e) => setSni(e.target.value)} className="font-mono" />
          </Field>
        )}
        {err && <p className="text-[13px] text-bad">{err}</p>}
        <button type="submit" className="hidden" />
      </form>
    </Dialog>
  );
}
