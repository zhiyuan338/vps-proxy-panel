import { ArrowDown, ArrowUp, CalendarClock, Cpu, HardDrive, KeyRound, MemoryStick, ShieldAlert, ShieldCheck, Smartphone, Wifi } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { Badge, Card, CardHeader, Empty, Progress, Ring, Skeleton } from "../components/ui";
import type { DayTraffic, OnlineDevice, Overview as OverviewData } from "../lib/api";
import { bytes, dateStr, daysLeft, duration, pct, rate, relTime } from "../lib/format";
import { useAnimatedNumber, useApi } from "../lib/hooks";
import { cn } from "../lib/utils";

export default function Overview({ go }: { go: (r: string) => void }) {
  const { data: o } = useApi<OverviewData>("overview", 5000);
  const { data: online } = useApi<OnlineDevice[]>("online", 5000);

  return (
    <div className="space-y-4 md:space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">概览</h1>
          <p className="mt-1 text-[13px] text-fg-2">
            {o ? (
              <>
                {o.system.hostname} · 下次清零 {dateStr(o.next_reset)}（{Math.max(0, daysLeft(o.next_reset))} 天后）
              </>
            ) : (
              <span className="inline-block h-4 w-48 align-middle skeleton" />
            )}
          </p>
        </div>
        {o && <StatusPills o={o} />}
      </div>

      <div className="grid grid-cols-2 gap-3 md:gap-4 xl:grid-cols-4">
        <PoolCard o={o} />
        <Stat
          label="今日流量"
          icon={<CalendarClock />}
          value={o ? bytes(o.today_up + o.today_down) : null}
          sub={o && <UpDown up={o.today_up} down={o.today_down} />}
        />
        <Stat
          label="在线设备"
          icon={<Smartphone />}
          value={o ? String(o.online) : null}
          sub={o && <span>{o.online > 0 ? "按 Key + IP 统计" : "当前没有连接"}</span>}
          live={!!o && o.online > 0}
        />
        <Stat
          label="可用 Key"
          icon={<KeyRound />}
          value={o ? `${o.keys_active}` : null}
          suffix={o ? ` / ${o.keys_total}` : undefined}
          sub={
            o && (
              <button onClick={() => go("keys")} className="text-accent hover:underline">
                管理 Key →
              </button>
            )
          }
        />
      </div>

      <div className="grid gap-4 lg:grid-cols-[1fr_340px] md:gap-5">
        <TrafficChart />
        <SystemCard o={o} />
      </div>

      <OnlineCard online={online} />
    </div>
  );
}

function StatusPills({ o }: { o: OverviewData }) {
  return (
    <div className="flex flex-wrap gap-2">
      {o.core.running ? (
        <Badge tone="ok" dot>
          代理运行中
        </Badge>
      ) : (
        <Badge tone="bad" dot>
          代理未运行
        </Badge>
      )}
      {o.cert.mode === "acme" ? (
        <Badge tone="neutral">
          <ShieldCheck className="h-3.5 w-3.5 text-ok" />
          证书剩 {Math.max(0, daysLeft(o.cert.not_after))} 天 · 自动续期
        </Badge>
      ) : (
        <Badge tone="warn">
          <ShieldAlert className="h-3.5 w-3.5" />
          自签证书
        </Badge>
      )}
    </div>
  );
}

function UpDown({ up, down }: { up: number; down: number }) {
  return (
    <span className="inline-flex items-center gap-2.5">
      <span className="inline-flex items-center gap-0.5">
        <ArrowUp className="h-3 w-3" />
        {bytes(up)}
      </span>
      <span className="inline-flex items-center gap-0.5">
        <ArrowDown className="h-3 w-3" />
        {bytes(down)}
      </span>
    </span>
  );
}

function Stat({
  label,
  icon,
  value,
  suffix,
  sub,
  live,
}: {
  label: string;
  icon: ReactNode;
  value: string | null;
  suffix?: string;
  sub?: ReactNode;
  live?: boolean;
}) {
  return (
    <Card className="p-4 md:p-5">
      <div className="flex items-center justify-between">
        <span className="text-[13px] text-fg-2">{label}</span>
        <span className="relative text-fg-3 [&_svg]:h-4 [&_svg]:w-4">
          {icon}
          {live && (
            <span className="absolute -top-0.5 -right-0.5 flex h-2 w-2">
              <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-ok opacity-60" />
              <span className="relative inline-flex h-2 w-2 rounded-full bg-ok" />
            </span>
          )}
        </span>
      </div>
      {value === null ? (
        <Skeleton className="mt-3 h-7 w-24" />
      ) : (
        <div className="mt-2 text-2xl font-semibold tracking-tight whitespace-nowrap tnum md:text-[28px]">
          {value}
          {suffix && <span className="text-base font-normal text-fg-3">{suffix}</span>}
        </div>
      )}
      <div className="mt-1.5 min-h-[18px] text-xs text-fg-3 tnum">{sub}</div>
    </Card>
  );
}

function PoolCard({ o }: { o: OverviewData | null }) {
  const used = o?.pool_used ?? 0;
  const anim = useAnimatedNumber(used);
  if (!o) {
    return (
      <Card className="p-4 md:p-5">
        <span className="text-[13px] text-fg-2">本月流量</span>
        <Skeleton className="mt-3 h-7 w-28" />
        <Skeleton className="mt-3 h-1.5 w-full" />
      </Card>
    );
  }
  const p = pct(used, o.pool_bytes);
  return (
    <Card className="p-4 md:p-5">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <span className="text-[13px] text-fg-2">本月流量</span>
          <div className="mt-2 text-2xl font-semibold tracking-tight whitespace-nowrap tnum md:text-[28px]">{bytes(anim)}</div>
          <div className="mt-1.5 text-xs text-fg-3 tnum">{o.pool_bytes > 0 ? (
              <>
                总池 {bytes(o.pool_bytes, 0)}
                <span className="sm:hidden"> · {Math.round(p)}%</span>
              </>
            ) : (
              "未设流量总池"
            )}</div>
        </div>
        {o.pool_bytes > 0 && (
          <div className="hidden sm:block">
          <Ring value={p} size={52} stroke={5}>
            <span className="text-[11px] font-semibold tnum">{Math.round(p)}%</span>
          </Ring>
          </div>
        )}
      </div>
      {o.pool_bytes > 0 && <Progress value={p} className="mt-2.5 sm:hidden" />}
    </Card>
  );
}

const ranges = [7, 30, 90];

function TrafficChart() {
  const [days, setDays] = useState(30);
  const { data } = useApi<DayTraffic[]>(`traffic?days=${days}`, 60000);
  const total = data?.reduce((s, d) => s + d.up + d.down, 0) ?? 0;
  const max = Math.max(1, ...(data?.map((d) => d.up + d.down) ?? [1]));
  // Pick a unit so the axis shows whole numbers.
  const unit = max >= 1024 ** 3 ? { n: 1024 ** 3, s: "GB" } : max >= 1024 ** 2 ? { n: 1024 ** 2, s: "MB" } : { n: 1024, s: "KB" };

  return (
    <Card>
      <CardHeader
        title="每日流量"
        desc={data ? `${days} 天合计 ${bytes(total)}` : "加载中…"}
        action={
          <div className="flex rounded-lg border border-line bg-surface-2 p-0.5">
            {ranges.map((r) => (
              <button
                key={r}
                onClick={() => setDays(r)}
                className={cn(
                  "rounded-md px-2.5 py-1 text-xs font-medium transition-colors",
                  days === r ? "bg-surface text-fg shadow-card" : "text-fg-3 hover:text-fg-2",
                )}
              >
                {r} 天
              </button>
            ))}
          </div>
        }
      />
      <div className="h-[240px] px-2 pb-3 md:h-[260px]">
        {data ? (
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={data} margin={{ top: 8, right: 12, left: 0, bottom: 0 }} barCategoryGap={days > 30 ? 1 : "22%"}>
              <CartesianGrid vertical={false} stroke="var(--border)" strokeDasharray="0" />
              <XAxis
                dataKey="day"
                tickFormatter={(d: string) => d.slice(5).replace("-", "/")}
                tick={{ fontSize: 11, fill: "var(--fg-3)" }}
                axisLine={false}
                tickLine={false}
                minTickGap={18}
              />
              <YAxis
                width={44}
                tickFormatter={(v: number) => `${Math.round(v / unit.n)}${unit.s === "GB" ? "G" : unit.s === "MB" ? "M" : "K"}`}
                tick={{ fontSize: 11, fill: "var(--fg-3)" }}
                axisLine={false}
                tickLine={false}
              />
              <Tooltip cursor={{ fill: "var(--surface-2)" }} content={<ChartTip />} />
              <Bar dataKey="down" stackId="t" fill="var(--chart-down)" radius={[0, 0, 0, 0]} maxBarSize={28} />
              <Bar dataKey="up" stackId="t" fill="var(--chart-up)" radius={[3, 3, 0, 0]} maxBarSize={28} />
            </BarChart>
          </ResponsiveContainer>
        ) : (
          <div className="flex h-full items-end gap-1.5 px-4 pb-6">
            {Array.from({ length: 24 }).map((_, i) => (
              <div key={i} className="skeleton flex-1" style={{ height: `${20 + ((i * 37) % 70)}%` }} />
            ))}
          </div>
        )}
      </div>
      <div className="flex items-center gap-4 border-t border-line px-5 py-3 text-xs text-fg-2">
        <Legend color="var(--chart-down)" label="下行" />
        <Legend color="var(--chart-up)" label="上行" />
      </div>
    </Card>
  );
}

function Legend({ color, label }: { color: string; label: string }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span className="h-2 w-2 rounded-[3px]" style={{ background: color }} />
      {label}
    </span>
  );
}

function ChartTip({ active, payload }: any) {
  if (!active || !payload?.length) return null;
  const d: DayTraffic = payload[0].payload;
  return (
    <div className="rounded-lg border border-line bg-elevated px-3 py-2 text-xs shadow-pop">
      <div className="mb-1 font-medium">{d.day}</div>
      <div className="space-y-0.5 text-fg-2 tnum">
        <div className="flex justify-between gap-6">
          <span>合计</span>
          <span className="text-fg">{bytes(d.up + d.down)}</span>
        </div>
        <div className="flex justify-between gap-6">
          <span>下行</span>
          <span>{bytes(d.down)}</span>
        </div>
        <div className="flex justify-between gap-6">
          <span>上行</span>
          <span>{bytes(d.up)}</span>
        </div>
      </div>
    </div>
  );
}

function Meter({ icon, label, value, detail }: { icon: ReactNode; label: string; value: number; detail: string }) {
  return (
    <div>
      <div className="mb-1.5 flex items-center justify-between text-[13px]">
        <span className="inline-flex items-center gap-2 text-fg-2 [&_svg]:h-4 [&_svg]:w-4 [&_svg]:text-fg-3">
          {icon}
          {label}
        </span>
        <span className="text-xs text-fg-3 tnum">{detail}</span>
      </div>
      <Progress value={value} />
    </div>
  );
}

function SystemCard({ o }: { o: OverviewData | null }) {
  const s = o?.system;
  return (
    <Card className="flex flex-col">
      <CardHeader title="服务器" desc={s ? `${s.os || "Linux"} · ${s.arch} · ${s.cpus} 核` : "加载中…"} />
      <div className="space-y-4 px-5 pb-4">
        {s ? (
          <>
            <Meter icon={<Cpu />} label="CPU" value={s.cpu} detail={`${s.cpu.toFixed(0)}% · 负载 ${s.load1.toFixed(2)}`} />
            <Meter icon={<MemoryStick />} label="内存" value={pct(s.mem_used, s.mem_total)} detail={`${bytes(s.mem_used)} / ${bytes(s.mem_total)}`} />
            <Meter icon={<HardDrive />} label="磁盘" value={pct(s.disk_used, s.disk_total)} detail={`${bytes(s.disk_used)} / ${bytes(s.disk_total)}`} />
          </>
        ) : (
          [0, 1, 2].map((i) => <Skeleton key={i} className="h-9 w-full" />)
        )}
      </div>
      <div className="mt-auto grid grid-cols-2 border-t border-line">
        <div className="border-r border-line px-5 py-3.5">
          <div className="flex items-center gap-1 text-xs text-fg-3">
            <ArrowUp className="h-3 w-3" /> 上传
          </div>
          <div className="mt-0.5 text-[15px] font-semibold tnum">{s ? rate(s.tx_rate) : "—"}</div>
        </div>
        <div className="px-5 py-3.5">
          <div className="flex items-center gap-1 text-xs text-fg-3">
            <ArrowDown className="h-3 w-3" /> 下载
          </div>
          <div className="mt-0.5 text-[15px] font-semibold tnum">{s ? rate(s.rx_rate) : "—"}</div>
        </div>
      </div>
      <div className="flex justify-between border-t border-line px-5 py-3 text-xs text-fg-3 tnum">
        <span>已运行 {s ? duration(s.uptime) : "—"}</span>
        <span>面板占用 {s ? bytes(s.proc_rss) : "—"}</span>
      </div>
    </Card>
  );
}

function OnlineCard({ online }: { online: OnlineDevice[] | null }) {
  return (
    <Card>
      <CardHeader title="在线设备" desc="当前有连接的设备，按 Key 和来源 IP 分组" />
      {!online ? (
        <div className="space-y-2 px-5 pb-5">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : online.length === 0 ? (
        <Empty icon={<Wifi />} title="暂无在线设备" desc="设备连上任意节点后会显示在这里" />
      ) : (
        <ul className="divide-y divide-line border-t border-line">
          {online.map((d) => (
            <li key={`${d.key_id}-${d.ip}`} className="flex items-center gap-3 px-5 py-3">
              <span className="relative flex h-2 w-2 shrink-0">
                <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-ok opacity-50" />
                <span className="relative inline-flex h-2 w-2 rounded-full bg-ok" />
              </span>
              <div className="min-w-0 flex-1">
                <div className="truncate text-[13px] font-medium">{d.key_name || `Key #${d.key_id}`}</div>
                <div className="truncate font-mono text-xs text-fg-3">{d.ip}</div>
              </div>
              <div className="hidden gap-1 sm:flex">
                {d.nodes.map((n) => (
                  <Badge key={n} tone="neutral">
                    {n}
                  </Badge>
                ))}
              </div>
              <div className="w-20 shrink-0 text-right text-xs text-fg-3">
                <div className="tnum">{d.conns} 个连接</div>
                <div>{relTime(d.since)}</div>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
