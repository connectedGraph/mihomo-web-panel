import { useEffect, useRef, useState, type CSSProperties } from "react";
import { ArrowDownUp } from "lucide-react";
import { Chip, Glyph } from "../stitch/components/ui";
import { Sparkline } from "../stitch/components/Sparkline";
import type { StreamConnStatus, Traffic } from "../lib/api";
import { rate, size } from "../lib/format";

const N = 60;

/**
 * 实时流量：由 WebSocket/SSE stream 推送驱动，前端维护 60 点滑窗，无轮询开销。
 */
export function TrafficCard({
  traffic,
  memoryBytes,
  connCount,
  streamStatus,
}: {
  traffic: Traffic;
  memoryBytes: number;
  connCount: number;
  streamStatus: StreamConnStatus;
}) {
  const [total, setTotal] = useState({ up: 0, down: 0 });
  const [hist, setHist] = useState<{ up: number[]; down: number[] }>({
    down: new Array(N).fill(0),
    up: new Array(N).fill(0),
  });
  const prevTs = useRef(0);

  useEffect(() => {
    if (!traffic.ts || traffic.ts === prevTs.current) return;
    prevTs.current = traffic.ts;
    setTotal((t) => ({ up: t.up + (traffic.up || 0), down: t.down + (traffic.down || 0) }));
    setHist((h) => ({
      down: [...h.down.slice(1), traffic.down || 0],
      up: [...h.up.slice(1), traffic.up || 0],
    }));
  }, [traffic]);

  const peak = Math.max(...hist.down, ...hist.up, 0);
  const statusChipTone =
    streamStatus === "live" ? "good" : streamStatus === "reconnecting" ? "warning" : "neutral";
  const statusText =
    streamStatus === "live"
      ? "实时流"
      : streamStatus === "reconnecting"
        ? "重连中…"
        : streamStatus === "connecting"
          ? "连接中"
          : "离线";

  return (
    <section className="card">
      <div className="card-head">
        <Glyph icon={ArrowDownUp} progress={peak > 0 ? 78 : 34} />
        <div className="card-head-main">
          <h2 className="card-title">实时流量</h2>
          <p className="card-desc">WebSocket 实时推送 · 60 点滑窗 · 零轮询开销</p>
        </div>
        <div className="card-head-aside">
          <Chip tone={statusChipTone} dot>
            {statusText}
          </Chip>
          <Chip>峰值 {rate(peak)}</Chip>
        </div>
      </div>

      <div className="card-body">
        <div className="metrics">
          <div className="metric">
            <span className="metric-label" style={{ "--metric-color": "var(--series-down)" } as CSSProperties}>
              <i />
              下载
            </span>
            <span className="metric-value">{rate(traffic.down)}</span>
          </div>
          <div className="metric">
            <span className="metric-label" style={{ "--metric-color": "var(--series-up)" } as CSSProperties}>
              <i />
              上传
            </span>
            <span className="metric-value">{rate(traffic.up)}</span>
          </div>
        </div>

        <div className="stat-line">
          <span>
            本次会话已收 <b>{size(total.down)}</b>
          </span>
          <span>
            已发 <b>{size(total.up)}</b>
          </span>
          <span style={{ marginLeft: "auto" }}>
            活跃连接 <b>{connCount}</b>
            {memoryBytes > 0 ? ` · 内存 ${size(memoryBytes)}` : ""}
          </span>
        </div>

        <Sparkline
          format={rate}
          series={[
            { key: "down", label: "下载", color: "var(--series-down)", values: hist.down },
            { key: "up", label: "上传", color: "var(--series-up)", values: hist.up },
          ]}
          timeLabel={(s) => (s === 0 ? "现在" : `${s} 秒前`)}
        />

        <div className="stat-line" style={{ borderTop: 0, paddingTop: 0, marginTop: -6 }}>
          <span>60 秒前</span>
          <span style={{ marginLeft: "auto" }}>现在</span>
        </div>

        <div className="legend">
          <span className="legend-item" style={{ "--swatch": "var(--series-down)" } as CSSProperties}>
            <i />
            下载速率
          </span>
          <span className="legend-item" style={{ "--swatch": "var(--series-up)" } as CSSProperties}>
            <i />
            上传速率
          </span>
        </div>
      </div>
    </section>
  );
}
