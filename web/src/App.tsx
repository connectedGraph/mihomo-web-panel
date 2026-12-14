import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowUpRight,
  Moon,
  RefreshCw,
  Server,
  Sun,
} from "lucide-react";
import {
  Button,
  Chip,
  Dot,
  Empty,
  IconButton,
  Toaster,
  dismiss,
  toast,
  toastSticky,
  useScrolled,
} from "./stitch/components/ui";
import { HeroRibbon } from "./stitch/components/HeroRibbon";
import { AppMarquee } from "./stitch/components/Marquee";
import { ControlCard } from "./components/ControlCard";
import { TrafficCard } from "./components/TrafficCard";
import { NodeList } from "./components/NodeList";
import { AppRules } from "./components/AppRules";
import {
  api,
  usePoll,
  type AppEntry,
  type ControlResp,
  type MetaResp,
  type StateResp,
} from "./lib/api";
import { clock } from "./lib/format";

/** 稳定的空数组：数据未到时避免每次渲染新建引用（会让下游 effect 反复触发） */
const EMPTY_APPS: AppEntry[] = [];

type Theme = "light" | "dark";

/** 后端没返回入口链接时的兜底：官方 WebUI（同源 external-ui） */
const DEFAULT_LINKS = [{ href: "/ui/", label: "官方 WebUI · MetaCubeXD" }];

export default function App() {
  const meta = usePoll<MetaResp>("/api/meta", 60000);
  const state = usePoll<StateResp>("/api/state", 15000);
  const ctrl = usePoll<ControlResp>("/api/control", 8000);
  const [running, setRunning] = useState<string[]>([]);
  const [busy, setBusy] = useState<string | null>(null);
  const [applying, setApplying] = useState(false);
  const emptyOnce = useRef(false);
  const scrolled = useScrolled();
  const [theme, setTheme] = useState<Theme>(() => {
    try {
      return localStorage.getItem("mihomo-panel-theme") === "dark" ? "dark" : "light";
    } catch {
      return "light";
    }
  });

  const apps = state.data?.apps ?? EMPTY_APPS;
  const links = meta.data?.links?.length ? meta.data.links : DEFAULT_LINKS;
  const version = state.data?.version?.version;
  const vText = version ? (/^v/i.test(version) ? version : `v${version}`) : "未运行";
  const c = ctrl.data;

  const modeLabel =
    c?.mode === "direct" ? "全局直连" : c?.mode === "global" ? "全局代理" : "规则分流";
  const guardActive = c?.guard?.active === "active";
  const guardDegraded = c?.guard?.state === "degraded";

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("mihomo-panel-theme", theme);
    } catch {
      /* 隐私窗口下存储不可用，忽略即可 */
    }
  }, [theme]);

  const loadRunning = useCallback(async () => {
    try {
      setRunning(await api<string[]>("/api/running"));
    } catch {
      /* 拿不到就保持旧列表 */
    }
  }, []);

  useEffect(() => {
    void loadRunning();
  }, [loadRunning]);

  /* 首次进页面拉不到数据时提示一次 */
  useEffect(() => {
    if (!emptyOnce.current && (state.error || ctrl.error)) {
      emptyOnce.current = true;
      toast(`读取面板数据失败：${state.error ?? ctrl.error}`, "err");
    }
  }, [state.error, ctrl.error]);

  /** 统一动作：busy 标记 + toast 结果 + 立刻刷新控制面 */
  const runAction = useCallback(
    async (key: string, label: string, payload: Record<string, unknown>) => {
      setBusy(key);
      const pending = toastSticky("执行中…", "info");
      try {
        await api("/api/action", payload);
        await ctrl.refresh();
        setBusy(null);
        toast(`✔ ${label}`, "ok");
        return true;
      } catch (e) {
        setBusy(null);
        toast(`✘ ${e instanceof Error ? e.message : String(e)}`, "err");
        return false;
      } finally {
        dismiss(pending);
      }
    },
    [ctrl],
  );

  const onControlAction = useCallback(
    (label: string, payload: Record<string, unknown>) => {
      const key = payload.action === "service" ? String(payload.value) : String(payload.action);
      void runAction(key, label, payload);
    },
    [runAction],
  );

  const onSelectNode = useCallback(
    (name: string) => {
      void runAction(name, `已切到 ${name}`, { action: "select", value: name });
    },
    [runAction],
  );

  const onApply = useCallback(
    async (next: AppEntry[], summary: string) => {
      setApplying(true);
      const pending = toastSticky("正在写入清单并热重载…", "info");
      try {
        const r = await api<{ ok: boolean; output: string }>("/api/apply", { apps: next });
        await state.refresh();
        toast(`✔ ${summary || "已应用"}${r.output ? `\n${r.output}` : ""}`, "ok");
        return true;
      } catch (e) {
        toast(`✘ ${e instanceof Error ? e.message : String(e)}`, "err");
        return false;
      } finally {
        setApplying(false);
        dismiss(pending);
      }
    },
    [state],
  );

  const refreshAll = useCallback(() => {
    void state.refresh();
    void ctrl.refresh();
    void loadRunning();
  }, [state, ctrl, loadRunning]);

  return (
    <div className="page">
      <header className="site-header" data-scrolled={scrolled}>
        <div className="header-bar">
          <a
            className="brand"
            href="#top"
            onClick={(e) => {
              e.preventDefault();
              window.scrollTo({ top: 0, behavior: "smooth" });
            }}
          >
            <span className="brand-mark" aria-hidden>
              <i />
              <i />
              <i />
            </span>
            <span className="brand-word">mihomo</span>
            <span className="exp-badge">control</span>
          </a>

          <div className="header-meta">
            <Chip tone={state.error ? "critical" : version ? "good" : "warning"} dot>
              {state.error ? "读取失败" : vText}
            </Chip>
            <Chip>{modeLabel}</Chip>
            <Chip tone={c?.tun ? "good" : "warning"}>TUN {c?.tun ? "开" : "关"}</Chip>
            <Chip tone={!guardActive ? "critical" : guardDegraded ? "warning" : "good"} dot>
              守护{!guardActive ? "未运行" : guardDegraded ? "降级" : "正常"}
            </Chip>
          </div>

          <nav className="header-nav" aria-label="相关面板">
            {links.map((l) => (
              <IconButton
                key={l.href}
                icon={ArrowUpRight}
                label={l.label}
                onClick={() => window.open(l.href, "_blank", "noopener")}
              />
            ))}
            <IconButton icon={RefreshCw} label="刷新全部数据" onClick={refreshAll} />
            <IconButton
              icon={theme === "dark" ? Sun : Moon}
              label={theme === "dark" ? "切换到浅色" : "切换到深色"}
              onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
            />
          </nav>
        </div>
      </header>

      <main className="main" id="top">
        <div className="container">
          <section className="hero">
            <HeroRibbon />
            <div className="hero-body">
            <p className="eyebrow">mihomo · process routing</p>
            <h1 className="hero-title">按进程分流</h1>
            <p className="hero-sub">
              TUN 接管全局流量，进程清单决定谁走代理、谁直连。改动写入清单后热重载，无需重启内核。
            </p>

            <dl className="hero-stats">
              <div className="hero-stat">
                <dt>当前模式</dt>
                <dd>
                  <Dot tone={c?.mode === "direct" ? "warning" : "accent"} />
                  <span>{modeLabel}</span>
                </dd>
              </div>
              <div className="hero-stat">
                <dt>TUN 接管</dt>
                <dd>
                  <Dot tone={c?.tun ? "good" : "idle"} />
                  <span>{c?.tun ? "已开启" : "已关闭"}</span>
                </dd>
              </div>
              <div className="hero-stat">
                <dt>出口节点</dt>
                <dd>
                  <span className="mono" style={{ fontSize: 12.5 }} title={c?.select || ""}>
                    {c?.select || "—"}
                  </span>
                </dd>
              </div>
              <div className="hero-stat">
                <dt>分流清单</dt>
                <dd>
                  <span>{apps.length} 个进程</span>
                </dd>
              </div>
            </dl>
            </div>
          </section>

          <div className="grid" style={{ marginTop: 18 }}>
            <div className="col-7 reveal">
              <ControlCard ctrl={c} busy={busy} version={vText} onAction={onControlAction} />
            </div>
            <div className="col-5 reveal reveal-2">
              <TrafficCard />
            </div>
            <div className="col-5 reveal reveal-2">
              <NodeList
                nodes={c?.nodes ?? []}
                select={c?.select}
                onSelect={onSelectNode}
                filter={meta.data?.node_filter}
                filterLabel={meta.data?.node_filter_label}
              />
            </div>
            <div className="col-7 reveal reveal-3">
              <AppRules
                apps={apps}
                running={running}
                onRefreshRunning={() => void loadRunning()}
                onApply={onApply}
                applying={applying}
              />
            </div>
          </div>

          <AppMarquee apps={apps} />

          {state.error && !apps.length ? (
            <div className="card" style={{ marginTop: 16 }}>
              <Empty
                icon={Server}
                title="读不到面板数据"
                desc={`后端返回：${state.error}`}
                action={
                  <Button size="sm" icon={RefreshCw} onClick={refreshAll}>
                    重试
                  </Button>
                }
              />
            </div>
          ) : null}
        </div>
      </main>

      <footer className="footer">
        <div className="horizon-glow" aria-hidden />
        <div className="container footer-inner">
          <div className="footer-top">
            <div>
              <p className="eyebrow" style={{ marginBottom: 14 }}>
                control plane
              </p>
              <h2 className="footer-word">mihomo</h2>
            </div>
            <nav className="footer-links" aria-label="相关入口">
              {links.map((l) => (
                <a key={l.href} href={l.href} target="_blank" rel="noreferrer">
                  {l.label}
                </a>
              ))}
            </nav>
          </div>

          <div className="footer-bottom">
            <span>{state.at ? `上次刷新 ${clock(state.at / 1000)}` : "尚未刷新"}</span>
            <span className="sep">·</span>
            <span>状态 15s / 控制 8s / 流量 1s</span>
            <span className="sep">·</span>
            <span>
              清单 <code>{meta.data?.app_list ?? "app-proxy.list"}</code>
            </span>
            <span className="sep">·</span>
            <span>
              订阅更新 <code>mihomo-update</code>
            </span>
            <span className="sep" style={{ marginLeft: "auto" }}>
              ·
            </span>
            <span>TUN + 进程规则 · 自愈守护</span>
          </div>
        </div>
      </footer>

      <Toaster />
    </div>
  );
}
