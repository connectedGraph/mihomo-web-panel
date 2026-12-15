import { useCallback, useEffect, useState } from "react";
import {
  Bell,
  Check,
  CloudDownload,
  Lock,
  Pause,
  Play,
  RefreshCw,
  Save,
  Settings2,
  ShieldAlert,
  Sparkles,
} from "lucide-react";
import {
  Button,
  Chip,
  Empty,
  Glyph,
  Input,
  Segmented,
  Select,
  toast,
  toastSticky,
  dismiss,
} from "../stitch/components/ui";
import {
  apiRequest,
  type ConfigV2Resp,
  type GuardState,
  type SubSyncResp,
} from "../lib/api";
import { ago, clock } from "../lib/format";

export function RulesSettingsView({ onSynced }: { onSynced: () => void }) {
  const [cfg, setCfg] = useState<ConfigV2Resp | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [syncOut, setSyncOut] = useState<SubSyncResp | null>(null);

  const [directRulesText, setDirectRulesText] = useState("");
  const [proxyRulesText, setProxyRulesText] = useState("");
  const [preferredText, setPreferredText] = useState("");
  const [resolveIPsText, setResolveIPsText] = useState("");

  const loadConfig = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiRequest<ConfigV2Resp>("/api/v2/config", "GET");
      setCfg(res);
      const webDirect = res.overlay.direct_blocks?.find((b) => b.name === "web-custom-direct");
      const webProxy = res.overlay.proxy_blocks?.find((b) => b.name === "web-custom-proxy");
      setDirectRulesText((webDirect?.rules ?? []).join("\n"));
      setProxyRulesText((webProxy?.rules ?? []).join("\n"));
      setPreferredText((res.overlay.preferred_nodes ?? []).join("\n"));
      setResolveIPsText((res.subscription.resolve_ips ?? []).join(", "));
    } catch (e) {
      toast(`读取配置失败：${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadConfig();
  }, [loadConfig]);

  const togglePreset = (id: string) => {
    if (!cfg || id === "local") return;
    const active = new Set(cfg.overlay.presets ?? []);
    if (active.has(id)) active.delete(id);
    else active.add(id);
    setCfg({
      ...cfg,
      overlay: { ...cfg.overlay, presets: Array.from(active) },
      presets: cfg.presets.map((p) => (p.id === id ? { ...p, active: active.has(id) } : p)),
    });
  };

  const saveConfig = async (applyNow: boolean) => {
    if (!cfg) return;
    setSaving(true);
    const tid = toastSticky(applyNow ? "正在保存配置并应用到 mihomo…" : "正在保存 panel.yaml…", "info");
    try {
      const parseLines = (raw: string) =>
        raw
          .split(/\r?\n/)
          .map((s) => s.trim())
          .filter(Boolean);

      const otherDirect = (cfg.overlay.direct_blocks ?? []).filter((b) => b.name !== "web-custom-direct");
      const customDirectRules = parseLines(directRulesText);
      const nextDirect = customDirectRules.length
        ? [...otherDirect, { name: "web-custom-direct", rules: customDirectRules }]
        : otherDirect;

      const otherProxy = (cfg.overlay.proxy_blocks ?? []).filter((b) => b.name !== "web-custom-proxy");
      const customProxyRules = parseLines(proxyRulesText);
      const nextProxy = customProxyRules.length
        ? [...otherProxy, { name: "web-custom-proxy", rules: customProxyRules }]
        : otherProxy;

      const payload = {
        subscription: {
          ...cfg.subscription,
          resolve_ips: resolveIPsText
            .split(/[,，\s]+/)
            .map((s) => s.trim())
            .filter(Boolean),
        },
        overlay: {
          ...cfg.overlay,
          direct_blocks: nextDirect,
          proxy_blocks: nextProxy,
          preferred_nodes: parseLines(preferredText),
        },
        apply_now: applyNow,
      };
      const res = await apiRequest<{ ok: boolean; error?: string; apply_output?: string }>(
        "/api/v2/config",
        "POST",
        payload,
      );
      if (!res.ok) {
        throw new Error(res.error || "保存或应用失败");
      }
      toast(
        applyNow
          ? `✔ 配置已保存并应用${res.apply_output ? `：${res.apply_output}` : ""}`
          : "✔ 已保存至 panel.yaml",
        "ok",
      );
      onSynced();
      await loadConfig();
    } catch (e) {
      toast(`✘ ${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setSaving(false);
      dismiss(tid);
    }
  };

  const syncSubscription = async (dryRun: boolean) => {
    setSyncing(true);
    const tid = toastSticky(dryRun ? "正在预检订阅拉取与覆盖…" : "正在拉取订阅并热重载…", "info");
    try {
      const res = await apiRequest<SubSyncResp>("/api/v2/sub/sync", "POST", {
        dry_run: dryRun,
        reload: !dryRun,
      });
      setSyncOut(res);
      if (!res.ok) throw new Error(res.error || "同步失败");
      toast(`✔ ${res.summary || "订阅同步完成"}`, "ok");
      onSynced();
    } catch (e) {
      toast(`✘ 订阅同步失败：${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setSyncing(false);
      dismiss(tid);
    }
  };

  if (loading || !cfg) {
    return (
      <section className="card">
        <div className="card-body">
          <Empty icon={Settings2} title="正在读取配置中心…" />
        </div>
      </section>
    );
  }

  return (
    <div className="v2-stack">
      <section className="card">
        <div className="card-head">
          <Glyph icon={CloudDownload} progress={cfg.subscription.url ? 90 : 25} />
          <div className="card-head-main">
            <h2 className="card-title">订阅管理与同步</h2>
            <p className="card-desc">
              配置文件 <code>{cfg.config_path}</code> · 内置直连 TLS-SNI 兜底解析，无需手工编辑脚本
            </p>
          </div>
          <div className="card-head-aside">
            <Button
              size="sm"
              variant="ghost"
              loading={syncing}
              onClick={() => void syncSubscription(true)}
            >
              dry-run 预检
            </Button>
            <Button
              size="sm"
              variant="glow"
              icon={RefreshCw}
              loading={syncing}
              disabled={!cfg.subscription.url}
              onClick={() => void syncSubscription(false)}
            >
              立即更新订阅
            </Button>
          </div>
        </div>

        <div className="card-body" style={{ display: "flex", flexDirection: "column", gap: 14 }}>
          <div className="v2-form-grid">
            <label className="v2-label" style={{ gridColumn: "span 2" }}>
              <span>订阅地址 (subscription.url)</span>
              <Input
                value={cfg.subscription.url}
                onChange={(e) =>
                  setCfg({ ...cfg, subscription: { ...cfg.subscription, url: e.target.value } })
                }
                placeholder="https://airport.example.com/api/v1/client/subscribe?token=..."
              />
            </label>
            <label className="v2-label">
              <span>User-Agent</span>
              <Input
                value={cfg.subscription.user_agent}
                onChange={(e) =>
                  setCfg({
                    ...cfg,
                    subscription: { ...cfg.subscription, user_agent: e.target.value },
                  })
                }
              />
            </label>
            <label className="v2-label">
              <span>定时 Cron</span>
              <Input
                value={cfg.subscription.cron}
                onChange={(e) =>
                  setCfg({ ...cfg, subscription: { ...cfg.subscription, cron: e.target.value } })
                }
              />
            </label>
            <label className="v2-label">
              <span>兜底解析域名 (resolve_host)</span>
              <Input
                value={cfg.subscription.resolve_host}
                onChange={(e) =>
                  setCfg({
                    ...cfg,
                    subscription: { ...cfg.subscription, resolve_host: e.target.value },
                  })
                }
                placeholder="可选，DNS 被污染时使用"
              />
            </label>
            <label className="v2-label">
              <span>兜底 IP 列表（逗号分隔）</span>
              <Input
                value={resolveIPsText}
                onChange={(e) => setResolveIPsText(e.target.value)}
                placeholder="例如 1.2.3.4, 5.6.7.8"
              />
            </label>
          </div>

          {syncOut ? (
            <div className="diff-box">
              <div>
                结果: {syncOut.ok ? "成功" : "失败"} · {syncOut.summary ?? syncOut.error}
              </div>
              {syncOut.downloaded_bytes ? (
                <div className="muted">
                  下载 {syncOut.downloaded_bytes} 字节 · 主策略组 {syncOut.target_group || "—"}
                  {syncOut.fallback_ip ? ` · 兜底 IP ${syncOut.fallback_ip}` : ""}
                </div>
              ) : null}
            </div>
          ) : null}
        </div>
      </section>

      <section className="card">
        <div className="card-head">
          <Glyph icon={Sparkles} progress={75} />
          <div className="card-head-main">
            <h2 className="card-title">AST 覆写预设与自定义规则</h2>
            <p className="card-desc">选择启用的内置预设与优先规则块，保存后经 mihomo -t 校验写入</p>
          </div>
          <div className="card-head-aside">
            <Button size="sm" variant="ghost" icon={Save} loading={saving} onClick={() => void saveConfig(false)}>
              仅保存
            </Button>
            <Button size="sm" variant="glow" icon={Check} loading={saving} onClick={() => void saveConfig(true)}>
              保存并应用
            </Button>
          </div>
        </div>

        <div className="card-body" style={{ display: "flex", flexDirection: "column", gap: 16 }}>
          <div className="v2-preset-grid">
            {cfg.presets.map((p) => (
              <div
                key={p.id}
                role="button"
                tabIndex={0}
                className="v2-preset"
                data-active={String(p.active)}
                onClick={() => togglePreset(p.id)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    togglePreset(p.id);
                  }
                }}
              >
                <input
                  type="checkbox"
                  checked={p.active}
                  disabled={p.id === "local"}
                  onChange={() => {}}
                  style={{ marginTop: 3 }}
                />
                <div>
                  <div className="v2-preset-title">
                    {p.title}{" "}
                    <span className="mono muted" style={{ fontSize: 11 }}>
                      ({p.id})
                    </span>
                  </div>
                  <div className="v2-preset-desc">{p.desc}</div>
                </div>
              </div>
            ))}
          </div>

          <div className="v2-form-grid">
            <label className="v2-label">
              <span>主策略组名 (留空自动识别)</span>
              <Input
                value={cfg.overlay.target_group}
                onChange={(e) =>
                  setCfg({ ...cfg, overlay: { ...cfg.overlay, target_group: e.target.value } })
                }
                placeholder="例如 SELECT / 🚀 节点选择"
              />
            </label>
            <label className="v2-label">
              <span>TUN 协议栈 (tun.stack)</span>
              <Select
                value={cfg.overlay.tun.stack || "mixed"}
                onChange={(e) =>
                  setCfg({
                    ...cfg,
                    overlay: {
                      ...cfg.overlay,
                      tun: { ...cfg.overlay.tun, stack: e.target.value },
                    },
                  })
                }
              >
                <option value="mixed">mixed</option>
                <option value="system">system</option>
                <option value="gvisor">gvisor</option>
              </Select>
            </label>
            <label className="v2-label">
              <span>TUN 启用状态</span>
              <Segmented<"on" | "off">
                label="overlay tun enable"
                value={cfg.overlay.tun.enable ? "on" : "off"}
                onChange={(v) =>
                  setCfg({
                    ...cfg,
                    overlay: {
                      ...cfg.overlay,
                      tun: { ...cfg.overlay.tun, enable: v === "on" },
                    },
                  })
                }
                options={[
                  { value: "on", label: "开启", tone: "good" },
                  { value: "off", label: "关闭", tone: "warning" },
                ]}
              />
            </label>
          </div>

          <div className="v2-grid-2">
            <label className="v2-label">
              <span>优先直连规则 (每行一条 mihomo 规则，如 DOMAIN-SUFFIX,example.cn,DIRECT)</span>
              <textarea
                className="v2-textarea"
                value={directRulesText}
                onChange={(e) => setDirectRulesText(e.target.value)}
                placeholder="DOMAIN-SUFFIX,zwu.edu.cn,DIRECT&#10;IP-CIDR,10.70.0.0/16,DIRECT,no-resolve"
              />
            </label>
            <label className="v2-label">
              <span>优先代理规则 (目标组可用 {`{TARGET}`} 占位)</span>
              <textarea
                className="v2-textarea"
                value={proxyRulesText}
                onChange={(e) => setProxyRulesText(e.target.value)}
                placeholder="DOMAIN-SUFFIX,claude.ai,{TARGET}&#10;DOMAIN-SUFFIX,anthropic.com,{TARGET}"
              />
            </label>
          </div>

          <label className="v2-label">
            <span>优选节点置顶顺序 (preferred_nodes，每行一个节点名)</span>
            <textarea
              className="v2-textarea"
              style={{ minHeight: 68 }}
              value={preferredText}
              onChange={(e) => setPreferredText(e.target.value)}
              placeholder="HK 01&#10;SG 02"
            />
          </label>
        </div>
      </section>
    </div>
  );
}

export function GuardAndSecurityView({
  guard,
  onRefreshControl,
}: {
  guard?: GuardState;
  onRefreshControl: () => void;
}) {
  const [cfg, setCfg] = useState<ConfigV2Resp | null>(null);
  const [guardDetail, setGuardDetail] = useState<GuardState | null>(guard ?? null);
  const [newAuthToken, setNewAuthToken] = useState("");
  const [newTelegramToken, setNewTelegramToken] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const [c, g] = await Promise.all([
        apiRequest<ConfigV2Resp>("/api/v2/config", "GET"),
        apiRequest<GuardState>("/api/v2/guard", "GET"),
      ]);
      setCfg(c);
      setGuardDetail(g);
    } catch (e) {
      toast(`读取守护配置失败：${e instanceof Error ? e.message : String(e)}`, "err");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (guard) setGuardDetail((prev) => ({ ...prev, ...guard }));
  }, [guard]);

  const runGuardAction = async (action: string, label: string) => {
    try {
      const res = await apiRequest<{ ok: boolean; guard: GuardState }>("/api/v2/guard/action", "POST", {
        action,
      });
      setGuardDetail(res.guard);
      onRefreshControl();
      toast(`✔ ${label}`, "ok");
    } catch (e) {
      toast(`✘ ${e instanceof Error ? e.message : String(e)}`, "err");
    }
  };

  const saveSecurityAndGuard = async (clearToken = false) => {
    if (!cfg) return;
    setSaving(true);
    try {
      const payload: Record<string, unknown> = {
        guard: {
          ...cfg.guard,
          notify: {
            ...cfg.guard.notify,
            ...(newTelegramToken.trim() ? { telegram_bot_token: newTelegramToken.trim() } : {}),
          },
        },
        clear_auth_token: clearToken,
      };
      if (newAuthToken.trim() && !clearToken) {
        payload.server = { ...cfg.server, auth_token: newAuthToken.trim() };
      }
      const res = await apiRequest<{ ok: boolean; error?: string }>("/api/v2/config", "POST", payload);
      if (!res.ok) throw new Error(res.error || "保存失败");
      setNewAuthToken("");
      setNewTelegramToken("");
      toast("✔ 守护与安全配置已保存", "ok");
      await load();
    } catch (e) {
      toast(`✘ ${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setSaving(false);
    }
  };

  const events = (guardDetail?.events ?? []).slice().reverse();

  return (
    <div className="v2-stack">
      <section className="card">
        <div className="card-head">
          <Glyph icon={ShieldAlert} progress={guardDetail?.state === "normal" ? 96 : 45} />
          <div className="card-head-main">
            <h2 className="card-title">自愈守护 v2 状态与事件时间线</h2>
            <p className="card-desc">分层探针 · 冷却窗口防抖 · 手动覆盖感知 · 最近 100 条状态迁移事件</p>
          </div>
          <div className="card-head-aside">
            <Button size="sm" variant="ghost" icon={RefreshCw} onClick={() => void runGuardAction("check", "已执行一次健康探测")}>
              立即探测
            </Button>
            {guardDetail?.paused || guardDetail?.manual_override ? (
              <Button size="sm" variant="glow" icon={Play} onClick={() => void runGuardAction("resume", "守护已恢复运行")}>
                恢复守护
              </Button>
            ) : (
              <Button size="sm" variant="ghost" icon={Pause} onClick={() => void runGuardAction("pause", "守护已暂停干预")}>
                暂停守护
              </Button>
            )}
          </div>
        </div>

        <div className="card-body" style={{ display: "flex", flexDirection: "column", gap: 14 }}>
          {guardDetail?.groups?.length ? (
            <div className="v2-preset-grid">
              {guardDetail.groups.map((g) => (
                <div key={g.name} className="v2-preset" data-active={String(g.state === "normal")}>
                  <div style={{ width: "100%" }}>
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                      <span className="v2-preset-title">
                        {g.group || g.name} {g.primary ? "(主组)" : ""}
                      </span>
                      <Chip tone={g.state === "normal" ? "good" : g.state === "degraded" ? "warning" : "neutral"} dot>
                        {g.state}
                      </Chip>
                    </div>
                    <div className="v2-preset-desc">
                      当前节点: <code>{g.active_node || "—"}</code> · 最近延迟: {g.last_probe_ms ? `${g.last_probe_ms}ms` : "—"}
                    </div>
                    {g.last_error ? <div className="v2-preset-desc" style={{ color: "var(--warning)" }}>{g.last_error}</div> : null}
                  </div>
                </div>
              ))}
            </div>
          ) : null}

          <div className="v2-timeline">
            {!events.length ? (
              <Empty icon={Bell} title="暂无守护切换或降级事件" desc="运行期间的节点切换、降级与恢复事件会记录在此" />
            ) : (
              events.map((ev, idx) => (
                <div key={`${ev.ts}-${idx}`} className="v2-event">
                  <Chip tone={ev.type === "degraded" ? "critical" : ev.type === "failover" ? "warning" : "good"}>
                    {ev.type}
                  </Chip>
                  <span className="mono">{clock(ev.ts)}</span>
                  <span className="muted">{ago(ev.ts)}</span>
                  {ev.group ? <code>{ev.group}</code> : null}
                  {ev.from_node || ev.to_node ? (
                    <span className="mono">
                      {ev.from_node || "—"} → <b>{ev.to_node || "—"}</b>
                    </span>
                  ) : null}
                  {ev.latency_ms ? <span className="muted">{ev.latency_ms}ms</span> : null}
                  <span className="muted">{ev.reason}</span>
                </div>
              ))
            )}
          </div>
        </div>
      </section>

      {cfg ? (
        <section className="card">
          <div className="card-head">
            <Glyph icon={Lock} progress={cfg.auth_token_set ? 100 : 40} />
            <div className="card-head-main">
              <h2 className="card-title">守护参数、告警通知与访问令牌</h2>
              <p className="card-desc">支持 Webhook POST JSON 与 Telegram Bot 告警；令牌字段留空表示保持现有密钥不变</p>
            </div>
            <div className="card-head-aside">
              <Button size="sm" variant="glow" icon={Save} loading={saving} onClick={() => void saveSecurityAndGuard(false)}>
                保存设置
              </Button>
            </div>
          </div>

          <div className="card-body" style={{ display: "flex", flexDirection: "column", gap: 14 }}>
            <div className="v2-form-grid">
              <label className="v2-label">
                <span>L1 探测 URL</span>
                <Input
                  value={cfg.guard.probe_url}
                  onChange={(e) => setCfg({ ...cfg, guard: { ...cfg.guard, probe_url: e.target.value } })}
                />
              </label>
              <label className="v2-label">
                <span>主策略组（留空自动）</span>
                <Input
                  value={cfg.guard.group}
                  onChange={(e) => setCfg({ ...cfg, guard: { ...cfg.guard, group: e.target.value } })}
                />
              </label>
              <label className="v2-label">
                <span>冷却防抖窗口 (秒)</span>
                <Input
                  type="number"
                  value={cfg.guard.cooldown_sec ?? 60}
                  onChange={(e) =>
                    setCfg({
                      ...cfg,
                      guard: { ...cfg.guard, cooldown_sec: Number(e.target.value) || 0 },
                    })
                  }
                />
              </label>
              <label className="v2-label">
                <span>失败阈值 / 恢复阈值</span>
                <div style={{ display: "flex", gap: 8 }}>
                  <Input
                    type="number"
                    value={cfg.guard.fail_threshold}
                    onChange={(e) =>
                      setCfg({
                        ...cfg,
                        guard: { ...cfg.guard, fail_threshold: Number(e.target.value) || 1 },
                      })
                    }
                  />
                  <Input
                    type="number"
                    value={cfg.guard.recover_threshold}
                    onChange={(e) =>
                      setCfg({
                        ...cfg,
                        guard: { ...cfg.guard, recover_threshold: Number(e.target.value) || 1 },
                      })
                    }
                  />
                </div>
              </label>
              <label className="v2-label">
                <span>Webhook URL</span>
                <Input
                  value={cfg.guard.notify?.webhook_url ?? ""}
                  onChange={(e) =>
                    setCfg({
                      ...cfg,
                      guard: {
                        ...cfg.guard,
                        notify: { ...cfg.guard.notify, webhook_url: e.target.value },
                      },
                    })
                  }
                  placeholder="https://example.com/webhook"
                />
              </label>
              <label className="v2-label">
                <span>Telegram Chat ID</span>
                <Input
                  value={cfg.guard.notify?.telegram_chat_id ?? ""}
                  onChange={(e) =>
                    setCfg({
                      ...cfg,
                      guard: {
                        ...cfg.guard,
                        notify: { ...cfg.guard.notify, telegram_chat_id: e.target.value },
                      },
                    })
                  }
                />
              </label>
              <label className="v2-label">
                <span>Telegram Bot Token {cfg.telegram_bot_set ? "(已配置)" : ""}</span>
                <Input
                  type="password"
                  value={newTelegramToken}
                  onChange={(e) => setNewTelegramToken(e.target.value)}
                  placeholder={cfg.telegram_bot_set ? "已脱敏，留空保持不变" : "输入 Bot Token"}
                />
              </label>
              <label className="v2-label">
                <span>面板访问令牌 (auth_token) {cfg.auth_token_set ? "(已启用)" : "(未启用)"}</span>
                <div style={{ display: "flex", gap: 8 }}>
                  <Input
                    type="password"
                    value={newAuthToken}
                    onChange={(e) => setNewAuthToken(e.target.value)}
                    placeholder={cfg.auth_token_set ? "输入新令牌以更换" : "设置非回环访问令牌"}
                  />
                  {cfg.auth_token_set ? (
                    <Button size="sm" variant="danger" onClick={() => void saveSecurityAndGuard(true)}>
                      清除
                    </Button>
                  ) : null}
                </div>
              </label>
            </div>
          </div>
        </section>
      ) : null}
    </div>
  );
}
