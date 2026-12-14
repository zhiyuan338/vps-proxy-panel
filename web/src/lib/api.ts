export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

// The panel lives under a random path; the API is always ./api relative to it.
const base = new URL("./api/", window.location.href.split("#")[0]).pathname;

export async function api<T = unknown>(path: string, init: { method?: string; body?: unknown } = {}): Promise<T> {
  const method = init.method ?? "GET";
  const res = await fetch(base + path.replace(/^\//, ""), {
    method,
    credentials: "same-origin",
    headers: {
      ...(init.body !== undefined ? { "Content-Type": "application/json" } : {}),
      ...(method !== "GET" ? { "X-VPSP": "1" } : {}),
    },
    body: init.body !== undefined ? JSON.stringify(init.body) : undefined,
  });
  let data: any = null;
  try {
    data = await res.json();
  } catch {
    /* empty body */
  }
  if (!res.ok) {
    if (res.status === 401 && path !== "login") onUnauthorized();
    throw new ApiError(res.status, data?.error ?? `请求失败（${res.status}）`);
  }
  return data as T;
}

export type Key = {
  id: number;
  name: string;
  token: string;
  pool_exempt?: boolean;
  limit_bytes: number;
  expire_at: number;
  enabled: boolean;
  blocked: "" | "limit" | "expired" | "pool";
  up: number;
  down: number;
  created_at: number;
  last_seen: number;
  sub_url: string;
  online: number;
};

export type Node = {
  id: string;
  name: string;
  sort: number;
  enabled: boolean;
  port: number;
  sni: string;
  protocol: string;
  network: "TCP" | "UDP";
};

export type SystemStats = {
  hostname: string;
  os: string;
  kernel: string;
  arch: string;
  uptime: number;
  cpus: number;
  cpu: number;
  load1: number;
  mem_used: number;
  mem_total: number;
  swap_used: number;
  swap_total: number;
  disk_used: number;
  disk_total: number;
  rx_rate: number;
  tx_rate: number;
  proc_rss: number;
};

export type Overview = {
  system: SystemStats;
  core: { running: boolean; started_at: string; error?: string };
  pool_bytes: number;
  pool_used: number;
  month_up: number;
  month_down: number;
  today_up: number;
  today_down: number;
  period_start: number;
  next_reset: number;
  keys_total: number;
  keys_active: number;
  online: number;
  cert: { mode: string; not_after: number; error?: string };
  version: string;
};

export type DayTraffic = { day: string; up: number; down: number };

export type OnlineDevice = {
  key_id: number;
  key_name: string;
  ip: string;
  conns: number;
  nodes: string[];
  since: number;
};

export type Settings = {
  host: string;
  label: string;
  pool_bytes: number;
  reset_day: number;
  panel_url: string;
  panel_port: number;
  version: string;
  auto_update: boolean;
};

export type UpdateStatus = {
  current: string;
  latest: string;
  latest_url: string;
  available: boolean;
  checked_at: string;
  error: string;
  updating: string;
  can_apply: boolean;
  reason: string;
  auto: boolean;
  auto_hour: number;
  custom: boolean;
};

export type AuditEntry = { id: number; ts: number; action: string; detail: string; ip: string };
