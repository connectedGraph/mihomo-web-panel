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
}

export interface GuardState {
  state?: "normal" | "degraded" | string;
  reason?: string;
  node?: string;
  ts?: number;
  active?: string;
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

/* ------------------------------------------------------------------ 请求 */

export async function api<T>(path: string, body?: unknown): Promise<T> {
  const init: RequestInit =
    body === undefined
      ? { cache: "no-store" }
      : {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
          cache: "no-store",
        };
  const r = await fetch(path, init);
  const text = await r.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    throw new Error(r.ok ? "响应不是 JSON" : `HTTP ${r.status}`);
  }
  if (!r.ok) {
    const msg = (data as { output?: string; error?: string } | null)?.output ??
      (data as { error?: string } | null)?.error;
    throw new Error(msg || `HTTP ${r.status}`);
  }
  return data as T;
}

/* ------------------------------------------------------------------ hooks */

/** 轮询一个 GET 接口；页面隐藏时暂停，重新可见立刻补一次。 */
export function usePoll<T>(path: string, intervalMs: number) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [at, setAt] = useState(0);
  const busy = useRef(false);
  const alive = useRef(true);

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const refresh = useCallback(async () => {
    if (busy.current) return;
    busy.current = true;
    try {
      const d = await api<T>(path);
      if (!alive.current) return;
      setData(d);
      setError(null);
      setAt(Date.now());
    } catch (e) {
      if (!alive.current) return;
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      busy.current = false;
      if (alive.current) setLoading(false);
    }
  }, [path]);

  useEffect(() => {
    void refresh();
    if (intervalMs <= 0) return;
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") void refresh();
    }, intervalMs);
    const onVis = () => {
      if (document.visibilityState === "visible") void refresh();
    };
    document.addEventListener("visibilitychange", onVis);
    return () => {
      window.clearInterval(id);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [refresh, intervalMs]);

  return { data, error, loading, at, refresh };
}
