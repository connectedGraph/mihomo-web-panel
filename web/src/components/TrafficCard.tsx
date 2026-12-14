import { useEffect, useRef, useState, type CSSProperties } from "react";
import { ArrowDownUp } from "lucide-react";
import { Chip, Glyph } from "../stitch/components/ui";
import { Sparkline } from "../stitch/components/Sparkline";
import { api, type Traffic } from "../lib/api";
import { rate, size } from "../lib/format";

const N = 60;

/**
 * 实时流量：每秒采样 /traffic，前端维护 60 点滑窗。
 * 两条序列同一量纲，共用一条 Y 轴；悬停给出十字线与逐点读数。
 */
export function TrafficCard() {
  const [cur, setCur] = useState<Traffic>({ up: 0, down: 0, ts: 0 });
  /* 会话累计：把每秒采样自行积分（mihomo 不提供累计值） */
  const [total, setTotal] = useState({ up: 0, down: 0 });
  const [hist, setHist] = useState<{ up: number[]; down: number[] }>({
    down: new Array(N).fill(0),
    up: new Array(N).fill(0),
  });
  const alive = useRef(true);
  const prevTs = useRef(0);

  useEffect(() => {
    alive.current = true;
    let timer = 0;

    const tick = async () => {
      if (document.visibilityState !== "visible") return;
      try {
        const d = await api<Traffic>("/api/traffic");
        if (!alive.current) return;
        setCur(d);
        /* 采样约 1 秒一次，字节数即这一秒的增量。
           先与上一帧 ts 比较，再记录 ts：反过来写会因为 setState 的
           updater 延迟执行而永远比不中。 */
        const fresh = d.ts && d.ts !== prevTs.current;
        if (d.ts) prevTs.current = d.ts;
        if (fresh) {
          setTotal((t) => ({ up: t.up + (d.up || 0), down: t.down + (d.down || 0) }));
        }
        setHist((h) => ({
          down: [...h.down.slice(1), d.down || 0],
          up: [...h.up.slice(1), d.up || 0],
        }));
      } catch {
        /* 单次采样失败不打扰用户，下一拍会自动恢复 */
      }
    };

    void tick();
    timer = window.setInterval(tick, 1000);
    return () => {
      alive.current = false;
      window.clearInterval(timer);
    };
  }, []);

  const peak = Math.max(...hist.down, ...hist.up,
    // 防止空数组时 Math.max 返回 -Infinity
    0);

  return (
    <section className="card">
      <div className="card-head">
        <Glyph icon={ArrowDownUp} progress={peak > 0 ? 78 : 34} />
        <div className="card-head-main">
          <h2 className="card-title">实时流量</h2>
          <p className="card-desc">mihomo /traffic · 每秒采样 · 60 点滑窗</p>
        </div>
        <div className="card-head-aside">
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
            <span className="metric-value">{rate(cur.down)}</span>
          </div>
          <div className="metric">
            <span className="metric-label" style={{ "--metric-color": "var(--series-up)" } as CSSProperties}>
              <i />
              上传
            </span>
            <span className="metric-value">{rate(cur.up)}</span>
          </div>
        </div>

        <div className="stat-line">
          <span>
            本次会话已收 <b>{size(total.down)}</b>
          </span>
          <span>
            已发 <b>{size(total.up)}</b>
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
