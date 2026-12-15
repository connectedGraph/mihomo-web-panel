import {
  Activity,
  Power,
  RotateCw,
  ShieldCheck,
  ShieldOff,
  Square,
  TriangleAlert,
} from "lucide-react";
import { Button, Chip, Dot, Glyph, Segmented } from "../stitch/components/ui";
import type { ControlResp } from "../lib/api";
import { ago, clock } from "../lib/format";

type Mode = "rule" | "global" | "direct";

const GUARD_NOTE: Record<string, string> = {
  start: "刚启动",
  failover: "已自动切节点",
  repair: "节点健康，已修回模式",
  restored: "已恢复",
  manual_override: "已检测到手动直连，暂停干预",
  external_direct_mode: "已检测到手动直连，暂停干预",
  paused: "已手动暂停",
  resumed: "已恢复守护",
};

export function ControlCard({
  ctrl,
  busy,
  version,
  onAction,
}: {
  ctrl: ControlResp | null;
  busy: string | null;
  version: string;
  onAction: (label: string, payload: Record<string, unknown>) => void;
}) {
  const mode = (ctrl?.mode ?? "rule") as Mode;
  const tun = ctrl?.tun ?? false;
  const svcOk = ctrl?.service?.active === "active";
  const guard = ctrl?.guard ?? {};
  const guardOk = guard.active === "active" || guard.state === "normal" || guard.state === "degraded";
  const degraded = guard.state === "degraded";
  const guardPaused = guard.state === "paused" || guard.paused;
  const guardOverride = guard.state === "manual_override" || guard.manual_override;

  return (
    <section className="card">
      <div className="card-head">
        <Glyph icon={Activity} progress={svcOk ? 100 : 18} />
        <div className="card-head-main">
          <h2 className="card-title">代理状态</h2>
          <p className="card-desc">模式与 TUN 走内核控制器，服务开关走系统服务</p>
        </div>
        <div className="card-head-aside">
          <Chip tone={svcOk ? "good" : "critical"} dot>
            {svcOk ? "运行中" : ctrl?.service?.active || "未运行"}
          </Chip>
        </div>
      </div>

      <div className="card-body card-body--spread">
        <div className="control-row">
          <span className="control-label">模式</span>
          <Segmented<Mode>
            label="代理模式"
            value={mode}
            onChange={(v) => onAction(`模式 → ${v}`, { action: "mode", value: v })}
            options={[
              { value: "rule", label: "规则", tone: "good" },
              { value: "global", label: "全局", tone: "warning" },
              { value: "direct", label: "直连", tone: "warning" },
            ]}
          />
          {mode === "direct" ? (
            <Chip tone="warning">
              <TriangleAlert size={11} />
              全部直连
            </Chip>
          ) : null}

          <span className="control-label" style={{ marginLeft: 10 }}>
            TUN
          </span>
          <Segmented<"on" | "off">
            label="TUN 开关"
            value={tun ? "on" : "off"}
            onChange={(v) =>
              onAction(v === "on" ? "已开启 TUN" : "已关闭 TUN", {
                action: "tun",
                value: v === "on",
              })
            }
            options={[
              { value: "off", label: "关", tone: "warning" },
              { value: "on", label: "开", tone: "good" },
            ]}
          />

          <span className="control-end">
            <span className="control-label">出口</span>
            <code className="inline-code">{ctrl?.select || "—"}</code>
          </span>
        </div>

        <div className="hr" />

        <div className="control-row">
          <span className="control-label">mihomo 服务</span>
          <div className="btn-group">
            <Button
              size="sm"
              icon={Power}
              loading={busy === "start"}
              onClick={() => onAction("mihomo 已启动", { action: "service", value: "start" })}
            >
              启动
            </Button>
            <Button
              size="sm"
              icon={RotateCw}
              loading={busy === "restart"}
              onClick={() => onAction("mihomo 已重启", { action: "service", value: "restart" })}
            >
              重启
            </Button>
            <Button
              size="sm"
              icon={Square}
              loading={busy === "stop"}
              onClick={() => onAction("mihomo 已停止", { action: "service", value: "stop" })}
            >
              停止
            </Button>
          </div>

          <span className="control-end">
            <span className="control-label">自愈守护</span>
            <Chip
              tone={
                !guardOk && !guardPaused && !guardOverride
                  ? "critical"
                  : degraded || guardOverride
                    ? "warning"
                    : guardPaused
                      ? "neutral"
                      : "good"
              }
              dot
            >
              {guardOverride
                ? "手动覆盖暂停"
                : guardPaused
                  ? "已暂停"
                  : !guardOk
                    ? "未运行"
                    : degraded
                      ? "降级 · 直连"
                      : "正常"}
            </Chip>
            {guard.ts ? (
              <span
                className="inline-note"
                title={`最近动作 ${clock(guard.ts)} · ${guard.node ?? ""}`}
              >
                {ago(guard.ts)}
                {GUARD_NOTE[guard.reason ?? ""] ? ` · ${GUARD_NOTE[guard.reason ?? ""]}` : ""}
              </span>
            ) : null}
          </span>
        </div>

        <div className="hr" />

        <div className="control-row">
          <Button
            variant="danger"
            size="sm"
            icon={ShieldOff}
            loading={busy === "panic"}
            onClick={() => onAction("已紧急直连（mode=direct，TUN 关闭）", { action: "panic" })}
          >
            紧急直连
          </Button>
          <Button
            variant="glow"
            size="sm"
            icon={ShieldCheck}
            loading={busy === "resume"}
            onClick={() => onAction("已恢复代理（mode=rule，TUN 开启）", { action: "resume" })}
          >
            恢复代理
          </Button>
          <span className="inline-note">节点挂掉卡死时，先点紧急直连，再排查</span>

          <span className="control-end current-node">
            <span className="control-label">当前节点</span>
            <code>{ctrl?.select || "—"}</code>
            {ctrl?.select ? <Dot tone="good" /> : null}
          </span>
        </div>

        <div className="hr" />

        <div className="control-row">
          <span className="control-label">内核</span>
          <code className="inline-code">mihomo {version}</code>
          <span className="control-label">控制器</span>
          <code className="inline-code">{ctrl?.controller ?? "127.0.0.1:9090"}</code>
          <span className="control-end">
            <span className="control-label">混合端口</span>
            <code className="inline-code">{ctrl?.["mixed-port"] ?? "—"}</code>
          </span>
        </div>
      </div>
    </section>
  );
}
