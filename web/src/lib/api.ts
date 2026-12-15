import { useCallback, useEffect, useRef, useState } from "react";

/* ------------------------------------------------------------------ 类型 */

export interface AppEntry {
  name: string;
  /** true = 强制直连（app-proxy.list 里带 ! 前缀） */
  direct: boolean;
}

export interface StateResp {
  apps: AppEntry[];
  version: { version?: string; meta?: boolean; error?: string };
}

export interface Traffic {
  up: number;
  down: number;
  ts: number;
  memory?: number;
  conn_count?: number;
}

export interface GuardEvent {
  ts: number;
  type: string;
  group?: string;
  from_node?: string;
  to_node?: string;
  reason: string;
  latency_ms?: number;
  detail?: string;
}

export interface GuardGroupStatus {
  name: string;
  group: string;
  primary: boolean;
  state: string;
  active_node?: string;
  consecutive_fails: number;
  consecutive_recovers: number;
  cooldown_until?: number;
  last_probe_ok: boolean;
  last_probe_ms?: number;
  last_error?: string;
  last_check_ts?: number;
}

export interface GuardState {
  state?: "normal" | "degraded" | "paused" | "manual_override" | string;
  reason?: string;
  node?: string;
  ts?: number;
  active?: string;
  paused?: boolean;
  manual_override?: boolean;
  manual_reason?: string;
  last_check_ts?: number;
  groups?: GuardGroupStatus[];
  events?: GuardEvent[];
}

export interface ControlResp {
  service: { active?: string; enabled?: string };
  guard: GuardState;
  mode?: "rule" | "global" | "direct" | string;
  tun?: boolean;
  "mixed-port"?: number;
  select?: string;
  nodes?: string[];
  controller?: string;
  service_name?: string;
  error?: string;
}

/** 后端 /api/meta：面板展示用的配置（入口链接、节点过滤、路径） */
export interface MetaResp {
  links?: Array<{ href: string; label: string }>;
  node_filter?: string;
  node_filter_label?: string;
  panel_port?: number;
  controller?: string;
  app_list?: string;
  service?: string;
  platform?: string;
}

export interface DelayResp {
  delay?: number;
  meanDelay?: number;
  message?: string;
}

export interface AuthStatusResp {
  auth_required: boolean;
  authenticated: boolean;
}

export interface ProcessInfo {
  name: string;
  display_name: string;
  exe?: string;
  cmdline?: string;
  truncated?: boolean;
  pid?: number;
  active_conns: number;
  upload_bytes?: number;
  download_bytes?: number;
}

export interface ProcessBundle {
  id: string;
  title: string;
  description: string;
  direct: boolean;
  apps: string[];
}

export interface ProcessesV2Resp {
  platform: string;
  processes: ProcessInfo[];
  bundles: ProcessBundle[];
}

export interface ConnectionView {
  id: string;
  process: string;
  host: string;
  dest_ip: string;
  dest_port: string;
  network: string;
  type: string;
  rule: string;
  rule_payload?: string;
  chains: string[];
  upload: number;
  download: number;
  start: string;
  duration_sec: number;
}

export interface ProcessConnSummary {
  process: string;
  count: number;
  upload: number;
  download: number;
}

export interface ConnectionsSummary {
  count: number;
  upload_total: number;
  download_total: number;
  memory?: number;
  by_process: Record<string, { count: number; upload: number; download: number }>;
  ts: number;
}

export interface ConnectionsV2Resp {
  count: number;
  total_count: number;
  upload_total: number;
  download_total: number;
  connections: ConnectionView[];
  by_process: ProcessConnSummary[];
  error?: string;
}

export interface LogEntry {
  type: string;
  payload: string;
  time: number;
}

export interface PresetView {
  id: string;
  title: string;
  desc: string;
  default_on: boolean;
  active: boolean;
  direct?: string[];
  proxy?: string[];
  fakeip?: string[];
}

export interface RuleBlock {
  name: string;
  rules: string[];
  fakeip?: string[];
}

export interface ConfigV2Resp {
  config_path: string;
  server: {
    listen: string;
    auth_token?: string;
    fallback_webui_port: number;
  };
  mihomo: {
    dir: string;
    bin: string;
    controller: string;
    mixed_port: number;
    service_name: string;
    service_control: string;
    service_needs_sudo: boolean;
  };
  subscription: {
    url: string;
    user_agent: string;
    timeout_sec: number;
    resolve_host: string;
    resolve_ips: string[];
    cron: string;
  };
  overlay: {
    target_group: string;
    presets: string[];
    tun: {
      enable: boolean;
      stack: string;
      auto_route: boolean;
      auto_redirect: boolean;
      auto_detect_interface: boolean;
      dns_hijack: string[];
    };
    direct_blocks?: RuleBlock[];
    proxy_blocks?: RuleBlock[];
    retired_proxies?: string[];
    custom_groups?: string[];
    extra_groups?: string[];
    extra_proxies?: string[];
    preferred_nodes?: string[];
    default_apps?: string[];
  };
  guard: {
    enabled: boolean;
    state_file?: string;
    probe_url: string;
    expect_status?: number;
    expect_body?: string;
    group: string;
    node_prefix: string;
    interval_sec: number;
    degraded_interval_sec: number;
    cooldown_sec?: number;
    fail_threshold: number;
    recover_threshold: number;
    probe_timeout_sec: number;
    node_timeout_sec: number;
    auto_failover: boolean;
    auto_restore: boolean;
    notify: {
      webhook_url?: string;
      telegram_bot_token?: string;
      telegram_chat_id?: string;
      events?: string[];
    };
  };
  presets: PresetView[];
  auth_token_set: boolean;
  mihomo_secret_set: boolean;
  telegram_bot_set: boolean;
}

export interface SubSyncResp {
  ok: boolean;
  downloaded_bytes?: number;
  fallback_ip?: string;
  summary?: string;
  changed?: boolean;
  dry_run?: boolean;
  reloaded?: boolean;
  closed_conns?: number;
  target_group?: string;
  warnings?: string[];
  error?: string;
}

export type StreamConnStatus = "connecting" | "live" | "reconnecting" | "offline";

/* ------------------------------------------------------------------ 请求 */

export class UnauthorizedError extends Error {
  constructor() {
    super("unauthorized");
  }
}

export async function apiRequest<T>(
  path: string,
  method: "GET" | "POST" | "DELETE" = "GET",
  body?: unknown,
): Promise<T> {
  const init: RequestInit = {
    method,
    cache: "no-store",
  };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body);
  }
  const r = await fetch(path, init);
  if (r.status === 401) {
    throw new UnauthorizedError();
  }
  const text = await r.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    throw new Error(r.ok ? "响应不是 JSON" : `HTTP ${r.status}`);
  }
  if (!r.ok) {
    const msg =
      (data as { output?: string; error?: string } | null)?.output ??
      (data as { error?: string } | null)?.error;
    throw new Error(msg || `HTTP ${r.status}`);
  }
  return data as T;
}

export async function api<T>(path: string, body?: unknown): Promise<T> {
  return apiRequest<T>(path, body === undefined ? "GET" : "POST", body);
}

/* ------------------------------------------------------------------ hooks */

/** 一次性或低频 GET 接口（如 /api/meta），支持手动 refresh */
export function useFetch<T>(path: string, enabled = true) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const refresh = useCallback(async () => {
    if (!enabled) return;
    try {
      const d = await apiRequest<T>(path, "GET");
      if (!alive.current) return;
      setData(d);
      setError(null);
    } catch (e) {
      if (!alive.current) return;
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (alive.current) setLoading(false);
    }
  }, [path, enabled]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return { data, error, loading, refresh };
}

interface StreamEnvelope {
  type: "snapshot" | "traffic" | "memory" | "connections" | "control" | "guard" | "state";
  ts: number;
  data: unknown;
}

/**
 * WebSocket 实时流订阅（断线自动重连，WebSocket 不可用时降级到 SSE）。
 * 彻底淘汰高频轮询：单条长连接接收流量、内存、连接摘要、控制状态与守护事件。
 */
export function useStream(enabled = true) {
  const [status, setStatus] = useState<StreamConnStatus>(enabled ? "connecting" : "offline");
  const [traffic, setTraffic] = useState<Traffic>({ up: 0, down: 0, ts: 0 });
  const [memoryBytes, setMemoryBytes] = useState(0);
  const [connSummary, setConnSummary] = useState<ConnectionsSummary | null>(null);
  const [control, setControl] = useState<ControlResp | null>(null);
  const [state, setState] = useState<StateResp | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [at, setAt] = useState(0);

  const handleEvent = useCallback((evt: StreamEnvelope) => {
    setAt(Date.now());
    setError(null);
    switch (evt.type) {
      case "snapshot": {
        const snap = evt.data as {
          traffic?: Traffic;
          memory?: { inuse?: number };
          connections?: ConnectionsSummary;
          control?: ControlResp;
          state?: StateResp;
        };
        if (snap.traffic) setTraffic(snap.traffic);
        if (snap.memory?.inuse) setMemoryBytes(snap.memory.inuse);
        if (snap.connections) setConnSummary(snap.connections);
        if (snap.control) setControl(snap.control);
        if (snap.state) setState(snap.state);
        break;
      }
      case "traffic": {
        const t = evt.data as Traffic;
        setTraffic(t);
        if (typeof t.memory === "number" && t.memory > 0) setMemoryBytes(t.memory);
        break;
      }
      case "memory": {
        const m = evt.data as { inuse?: number };
        if (typeof m.inuse === "number") setMemoryBytes(m.inuse);
        break;
      }
      case "connections":
        setConnSummary(evt.data as ConnectionsSummary);
        break;
      case "control":
        setControl(evt.data as ControlResp);
        break;
      case "guard": {
        const g = evt.data as GuardState;
        setControl((prev) => (prev ? { ...prev, guard: { ...prev.guard, ...g } } : prev));
        break;
      }
      case "state":
        setState(evt.data as StateResp);
        break;
    }
  }, []);

  const refresh = useCallback(async () => {
    if (!enabled) return;
    try {
      const [st, ct] = await Promise.all([
        apiRequest<StateResp>("/api/state", "GET"),
        apiRequest<ControlResp>("/api/control", "GET"),
      ]);
      setState(st);
      setControl(ct);
      setAt(Date.now());
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [enabled]);

  useEffect(() => {
    if (!enabled) {
      setStatus("offline");
      return;
    }

    let disposed = false;
    let ws: WebSocket | null = null;
    let es: EventSource | null = null;
    let retryTimer = 0;
    let attempt = 0;
    let wsFailures = 0;

    const cleanupTransport = () => {
      if (ws) {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onerror = null;
        ws.onclose = null;
        ws.close();
        ws = null;
      }
      if (es) {
        es.close();
        es = null;
      }
    };

    const scheduleReconnect = () => {
      if (disposed) return;
      attempt += 1;
      setStatus("reconnecting");
      const delay = Math.min(5000, 500 * Math.pow(1.6, Math.min(attempt, 5)));
      retryTimer = window.setTimeout(connect, delay);
    };

    const connectSSE = () => {
      if (disposed) return;
      cleanupTransport();
      es = new EventSource("/api/v2/stream?transport=sse");
      const bindType = (type: string) => {
        es?.addEventListener(type, (ev) => {
          try {
            handleEvent(JSON.parse((ev as MessageEvent).data) as StreamEnvelope);
          } catch {
            /* 忽略非法 JSON 帧 */
          }
        });
      };
      ["snapshot", "traffic", "memory", "connections", "control", "guard", "state"].forEach(bindType);
      es.onopen = () => {
        if (disposed) return;
        attempt = 0;
        setStatus("live");
      };
      es.onerror = () => {
        if (disposed) return;
        es?.close();
        es = null;
        scheduleReconnect();
      };
    };

    const connect = () => {
      if (disposed) return;
      cleanupTransport();
      setStatus(attempt === 0 ? "connecting" : "reconnecting");

      // 若连续多次 WebSocket 握手失败（如特定反代环境），自动降级为 SSE
      if (wsFailures >= 2 || typeof WebSocket === "undefined") {
        connectSSE();
        return;
      }

      const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
      const wsURL = `${proto}//${window.location.host}/api/v2/stream`;
      let opened = false;
      ws = new WebSocket(wsURL);
      ws.onopen = () => {
        if (disposed) return;
        opened = true;
        attempt = 0;
        wsFailures = 0;
        setStatus("live");
      };
      ws.onmessage = (ev) => {
        try {
          handleEvent(JSON.parse(String(ev.data)) as StreamEnvelope);
        } catch {
          /* 忽略损坏帧 */
        }
      };
      ws.onclose = () => {
        if (disposed) return;
        if (!opened) wsFailures += 1;
        scheduleReconnect();
      };
      ws.onerror = () => {
        if (!opened) wsFailures += 1;
      };
    };

    void refresh();
    connect();

    const onOnline = () => {
      if (!disposed && status !== "live") {
        window.clearTimeout(retryTimer);
        attempt = 0;
        connect();
      }
    };
    window.addEventListener("online", onOnline);

    return () => {
      disposed = true;
      window.clearTimeout(retryTimer);
      window.removeEventListener("online", onOnline);
      cleanupTransport();
    };
  }, [enabled, handleEvent, refresh]);

  return {
    status,
    traffic,
    memoryBytes,
    connSummary,
    control,
    state,
    error,
    at,
    refresh,
  };
}
