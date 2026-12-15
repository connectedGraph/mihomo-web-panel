import { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  ArrowUpRight,
  Lock,
  Moon,
  RefreshCw,
  Server,
  Settings2,
  ShieldAlert,
  Sliders,
  Sun,
} from "lucide-react";
import {
  Button,
  Chip,
  Dot,
  Empty,
  IconButton,
  Input,
  Modal,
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
import { ConnectionsPanel } from "./components/ConnectionDrawer";
import { GuardAndSecurityView, RulesSettingsView } from "./components/SettingsView";
import {
  api,
  apiRequest,
  useFetch,
  useStream,
  type AppEntry,
  type AuthStatusResp,
  type MetaResp,
  type ProcessBundle,
  type ProcessInfo,
  type ProcessesV2Resp,
} from "./lib/api";
import { clock } from "./lib/format";

const EMPTY_APPS: AppEntry[] = [];
const EMPTY_PROCS: ProcessInfo[] = [];
const EMPTY_BUNDLES: ProcessBundle[] = [];

type Theme = "light" | "dark";
type ViewTab = "overview" | "connections" | "settings" | "guard";

const DEFAULT_LINKS = [{ href: "/ui/", label: "官方 WebUI · MetaCubeXD" }];

export default function App() {
  const [authStatus, setAuthStatus] = useState<AuthStatusResp>({
    auth_required: false,
    authenticated: true,
  });
  const [authChecked, setAuthChecked] = useState(false);
  const [loginToken, setLoginToken] = useState("");
  const [loggingIn, setLoggingIn] = useState(false);

  const authReady = authChecked && (!authStatus.auth_required || authStatus.authenticated);

  const meta = useFetch<MetaResp>("/api/meta", authReady);
  const stream = useStream(authReady);

  const [view, setView] = useState<ViewTab>("overview");
  const [processes, setProcesses] = useState<ProcessInfo[]>(EMPTY_PROCS);
  const [bundles, setBundles] = useState<ProcessBundle[]>(EMPTY_BUNDLES);
  const [inspectProc, setInspectProc] = useState<string | null>(null);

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

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("mihomo-panel-theme", theme);
    } catch {
      /* 隐私模式忽略 */
    }
  }, [theme]);

  const checkAuth = useCallback(async () => {
    try {
      const st = await apiRequest<AuthStatusResp>("/api/auth/status", "GET");
      setAuthStatus(st);
    } catch {
      setAuthStatus({ auth_required: false, authenticated: true });
    } finally {
      setAuthChecked(true);
    }
  }, []);

  useEffect(() => {
    void checkAuth();
  }, [checkAuth]);

  const submitLogin = async () => {
    if (!loginToken.trim()) return;
    setLoggingIn(true);
    try {
      await apiRequest("/api/auth/login", "POST", { token: loginToken.trim() });
      setLoginToken("");
      await checkAuth();
      toast("✔ 登录成功", "ok");
    } catch (e) {
      toast(`✘ 令牌错误：${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setLoggingIn(false);
    }
  };

  const loadProcesses = useCallback(async () => {
    if (!authReady) return;
    try {
      const res = await apiRequest<ProcessesV2Resp>("/api/v2/processes", "GET");
      setProcesses(res.processes ?? EMPTY_PROCS);
      setBundles(res.bundles ?? EMPTY_BUNDLES);
    } catch {
      /* 忽略瞬时失败 */
    }
  }, [authReady]);

  useEffect(() => {
    void loadProcesses();
  }, [loadProcesses]);

  useEffect(() => {
    if (authReady && !emptyOnce.current && stream.error) {
      emptyOnce.current = true;
      toast(`读取面板数据失败：${stream.error}`, "err");
    }
  }, [authReady, stream.error]);

  const apps = stream.state?.apps ?? EMPTY_APPS;
  const links = meta.data?.links?.length ? meta.data.links : DEFAULT_LINKS;
  const version = stream.state?.version?.version;
  const vText = version ? (/^v/i.test(version) ? version : `v${version}`) : "未运行";
  const c = stream.control;

  const modeLabel =
    c?.mode === "direct" ? "全局直连" : c?.mode === "global" ? "全局代理" : "规则分流";
  const guardActive =
    c?.guard?.active === "active" ||
    c?.guard?.state === "normal" ||
    c?.guard?.state === "degraded";
  const guardDegraded = c?.guard?.state === "degraded";
  const guardOverride = c?.guard?.state === "manual_override" || c?.guard?.manual_override;

  const runAction = useCallback(
    async (key: string, label: string, payload: Record<string, unknown>) => {
      setBusy(key);
      const pending = toastSticky("执行中…", "info");
      try {
        await api("/api/action", payload);
        await stream.refresh();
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
    [stream],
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
        await stream.refresh();
        void loadProcesses();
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
    [stream, loadProcesses],
  );

  const onDisconnectProcess = useCallback(
    async (procName: string) => {
      try {
        const res = await apiRequest<{ ok: boolean; closed: number }>(
          `/api/v2/connections?process=${encodeURIComponent(procName)}`,
          "DELETE",
        );
        toast(`✔ 已断开 ${procName} 的 ${res.closed} 条连接`, "ok");
        void loadProcesses();
      } catch (e) {
        toast(`✘ 断链失败：${e instanceof Error ? e.message : String(e)}`, "err");
      }
    },
    [loadProcesses],
  );

  const refreshAll = useCallback(() => {
    void stream.refresh();
    void loadProcesses();
    void meta.refresh();
  }, [stream, loadProcesses, meta]);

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
            <Chip tone={stream.error ? "critical" : version ? "good" : "warning"} dot>
              {stream.error ? "读取失败" : vText}
            </Chip>
            <Chip>{modeLabel}</Chip>
            <Chip tone={c?.tun ? "good" : "warning"}>TUN {c?.tun ? "开" : "关"}</Chip>
            <Chip
              tone={
                guardOverride || guardDegraded
                  ? "warning"
                  : !guardActive
                    ? "critical"
                    : "good"
              }
              dot
            >
              守护
              {guardOverride
                ? "手动暂停"
                : !guardActive
                  ? "未运行"
                  : guardDegraded
                    ? "降级"
                    : "正常"}
            </Chip>
            <Chip tone={stream.status === "live" ? "good" : "warning"}>
              {stream.status === "live" ? "WS 实时" : stream.status === "reconnecting" ? "重连中" : "待连接"}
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
              <p className="eyebrow">mihomo · process routing · v2</p>
              <h1 className="hero-title">按进程分流与实时控制中心</h1>
              <p className="hero-sub">
                WebSocket 实时流驱动态势感知，AST 引擎无损覆写配置，支持进程连接穿透与浏览器全量运维。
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
                  <dt>活跃连接 / 规则</dt>
                  <dd>
                    <span>
                      {stream.connSummary?.count ?? 0} 连接 · {apps.length} 进程
                    </span>
                  </dd>
                </div>
              </dl>
            </div>
          </section>

          <div className="v2-tabs" role="tablist" aria-label="功能视图切换">
            <button
              type="button"
              role="tab"
              className="v2-tab"
              aria-selected={view === "overview"}
              onClick={() => setView("overview")}
            >
              <Sliders size={14} /> 总览与进程分流
            </button>
            <button
              type="button"
              role="tab"
              className="v2-tab"
              aria-selected={view === "connections"}
              onClick={() => setView("connections")}
            >
              <Activity size={14} /> 连接诊断与日志 ({stream.connSummary?.count ?? 0})
            </button>
            <button
              type="button"
              role="tab"
              className="v2-tab"
              aria-selected={view === "settings"}
              onClick={() => setView("settings")}
            >
              <Settings2 size={14} /> 订阅与规则配置
            </button>
            <button
              type="button"
              role="tab"
              className="v2-tab"
              aria-selected={view === "guard"}
              onClick={() => setView("guard")}
            >
              <ShieldAlert size={14} /> 守护事件与安全
            </button>
          </div>

          {view === "overview" ? (
            <>
              <div className="grid" style={{ marginTop: 18 }}>
                <div className="col-7 reveal">
                  <ControlCard ctrl={c} busy={busy} version={vText} onAction={onControlAction} />
                </div>
                <div className="col-5 reveal reveal-2">
                  <TrafficCard
                    traffic={stream.traffic}
                    memoryBytes={stream.memoryBytes}
                    connCount={stream.connSummary?.count ?? 0}
                    streamStatus={stream.status}
                  />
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
                    processes={processes}
                    bundles={bundles}
                    connSummary={stream.connSummary}
                    onRefreshRunning={() => void loadProcesses()}
                    onApply={onApply}
                    onInspectProcess={(proc) => setInspectProc(proc)}
                    onDisconnectProcess={onDisconnectProcess}
                    applying={applying}
                  />
                </div>
              </div>

              <AppMarquee apps={apps} />

              {stream.error && !apps.length ? (
                <div className="card" style={{ marginTop: 16 }}>
                  <Empty
                    icon={Server}
                    title="读不到面板数据"
                    desc={`后端返回：${stream.error}`}
                    action={
                      <Button size="sm" icon={RefreshCw} onClick={refreshAll}>
                        重试
                      </Button>
                    }
                  />
                </div>
              ) : null}
            </>
          ) : null}

          {view === "connections" ? (
            <div className="v2-stack">
              <ConnectionsPanel />
            </div>
          ) : null}

          {view === "settings" ? <RulesSettingsView onSynced={refreshAll} /> : null}

          {view === "guard" ? (
            <GuardAndSecurityView guard={c?.guard} onRefreshControl={() => void stream.refresh()} />
          ) : null}
        </div>
      </main>

      <ConnectionsPanel
        asModal
        open={inspectProc !== null}
        initialProcess={inspectProc ?? ""}
        onClose={() => setInspectProc(null)}
      />

      <Modal
        open={authChecked && authStatus.auth_required && !authStatus.authenticated}
        onClose={() => {}}
        title="需要身份验证"
        desc="当前控制面板已启用 auth_token 访问保护，请输入访问令牌解锁操作。"
        footer={
          <Button variant="glow" icon={Lock} loading={loggingIn} onClick={() => void submitLogin()}>
            登录解锁
          </Button>
        }
      >
        <Input
          type="password"
          value={loginToken}
          onChange={(e) => setLoginToken(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") void submitLogin();
          }}
          placeholder="输入 server.auth_token"
        />
      </Modal>

      <footer className="footer">
        <div className="horizon-glow" aria-hidden />
        <div className="container footer-inner">
          <div className="footer-top">
            <div>
              <p className="eyebrow" style={{ marginBottom: 14 }}>
                control plane v2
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
            <span>{stream.at ? `上次同步 ${clock(stream.at / 1000)}` : "等待实时流"}</span>
            <span className="sep">·</span>
            <span>WebSocket 实时流（零轮询）</span>
            <span className="sep">·</span>
            <span>
              清单 <code>{meta.data?.app_list ?? "app-proxy.list"}</code>
            </span>
            <span className="sep" style={{ marginLeft: "auto" }}>
              ·
            </span>
            <span>TUN + AST 引擎 · 自愈守护 v2</span>
          </div>
        </div>
      </footer>

      <Toaster />
    </div>
  );
}
