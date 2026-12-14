import { useId, useMemo, useRef, useState, type CSSProperties, type PointerEvent } from "react";

export interface SparkSeries {
  key: string;
  label: string;
  color: string;
  values: number[];
}

const W = 600;

function smoothPath(points: Array<[number, number]>): string {
  if (points.length < 2) return "";
  const d = [`M ${points[0][0].toFixed(2)} ${points[0][1].toFixed(2)}`];
  for (let i = 0; i < points.length - 1; i += 1) {
    const p0 = points[i - 1] ?? points[i];
    const p1 = points[i];
    const p2 = points[i + 1];
    const p3 = points[i + 2] ?? p2;
    const c1x = p1[0] + (p2[0] - p0[0]) / 6;
    const c1y = p1[1] + (p2[1] - p0[1]) / 6;
    const c2x = p2[0] - (p3[0] - p1[0]) / 6;
    const c2y = p2[1] - (p3[1] - p1[1]) / 6;
    d.push(
      `C ${c1x.toFixed(2)} ${c1y.toFixed(2)} ${c2x.toFixed(2)} ${c2y.toFixed(2)} ${p2[0].toFixed(2)} ${p2[1].toFixed(2)}`,
    );
  }
  return d.join(" ");
}

/**
 * 实时折线 + 面积图。
 * 两条序列同一量纲（字节/秒），共用一条 Y 轴；悬停显示十字线与读数。
 */
export function Sparkline({
  series,
  format,
  height = 104,
  timeLabel,
}: {
  series: SparkSeries[];
  format: (n: number) => string;
  height?: number;
  timeLabel?: (backSeconds: number) => string;
}) {
  const uid = useId().replace(/[:]/g, "");
  const wrap = useRef<HTMLDivElement>(null);
  const [hover, setHover] = useState<number | null>(null);

  const count = Math.max(2, ...series.map((s) => s.values.length));
  const max = Math.max(1, ...series.flatMap((s) => s.values));
  const top = 8;
  const bottom = height - 6;

  const geometry = useMemo(() => {
    const toPoints = (values: number[]): Array<[number, number]> => {
      const offset = count - values.length;
      return values.map((v, i) => {
        const x = ((i + offset) / (count - 1)) * W;
        const y = bottom - (Math.max(0, v) / max) * (bottom - top);
        return [x, y] as [number, number];
      });
    };
    return series.map((s) => {
      const points = toPoints(s.values);
      const line = smoothPath(points);
      const area =
        points.length > 1
          ? `${line} L ${W} ${bottom} L ${points[0][0]} ${bottom} Z`
          : "";
      return { ...s, points, line, area };
    });
  }, [series, count, max, bottom, top]);

  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    const el = wrap.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width));
    setHover(Math.round(ratio * (count - 1)));
  };

  const hoverRatio = hover == null ? 0 : hover / (count - 1);
  const tipLeft = Math.min(88, Math.max(12, hoverRatio * 100));

  return (
    <div
      className="spark"
      ref={wrap}
      onPointerMove={onMove}
      onPointerLeave={() => setHover(null)}
    >
      <svg viewBox={`0 0 ${W} ${height}`} role="img" aria-label="最近一分钟实时速率">
        <defs>
          {geometry.map((g) => (
            <linearGradient key={g.key} id={`${uid}-${g.key}`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={g.color} stopOpacity="0.5" />
              <stop offset="100%" stopColor={g.color} stopOpacity="0" />
            </linearGradient>
          ))}
        </defs>

        {[0, 0.5, 1].map((r) => (
          <line
            key={r}
            className="spark-grid"
            x1={0}
            x2={W}
            y1={top + (bottom - top) * r}
            y2={top + (bottom - top) * r}
          />
        ))}

        {geometry.map((g, i) =>
          i === 0 && g.area ? (
            <path key={`area-${g.key}`} className="spark-area" d={g.area} fill={`url(#${uid}-${g.key})`} />
          ) : null,
        )}

        {geometry.map((g, i) => (
          <path
            key={`line-${g.key}`}
            className="spark-line"
            d={g.line}
            stroke={g.color}
            style={{ opacity: i === 0 ? 1 : 0.9 }}
          />
        ))}

        {geometry.map((g) => {
          const last = g.points[g.points.length - 1];
          return last ? (
            <circle
              key={`dot-${g.key}`}
              className="spark-dot"
              cx={last[0]}
              cy={last[1]}
              r={3}
              fill={g.color}
            />
          ) : null;
        })}

        {hover != null
          ? geometry.map((g) => {
              const p = g.points[hover];
              return p ? (
                <circle key={`hov-${g.key}`} cx={p[0]} cy={p[1]} r={3.4} fill={g.color} stroke="var(--surface-container)" strokeWidth={2} />
              ) : null;
            })
          : null}

        {hover != null ? (
          <line
            className="spark-cursor"
            x1={hoverRatio * W}
            x2={hoverRatio * W}
            y1={0}
            y2={height}
          />
        ) : null}
      </svg>

      {hover != null ? (
        <div className="spark-tip" style={{ left: `${tipLeft}%`, top: 8 }}>
          <div className="spark-tip-head">
            {timeLabel ? timeLabel(count - 1 - hover) : `${count - 1 - hover}s 前`}
          </div>
          {geometry.map((g) => (
            <div className="spark-tip-row" key={g.key} style={{ "--row-color": g.color } as CSSProperties}>
              <i />
              <span>{g.label}</span>
              <b>{format(g.values[hover] ?? 0)}</b>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}
