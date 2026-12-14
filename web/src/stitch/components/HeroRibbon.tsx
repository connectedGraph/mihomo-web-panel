import { useId, type CSSProperties } from "react";

/* 8 字闭合轨迹：坐标与弧线参数取自 Stitch Loop 原站（viewBox 552 × 269） */
const FIGURE_8_PATH =
  "M 0.5 134.5 A 133.3 133.7 0 0 1 246.8 63.6 C 275.4 109.4 276.6 159.6 305.2 205.4 A 133.3 133.7 0 0 0 551.5 134.5 A 133.3 133.7 0 0 0 305.2 63.6 C 276.6 109.4 275.4 159.6 246.8 205.4 A 133.3 133.7 0 0 1 0.5 134.5 Z";

interface Step {
  length: number;
  width: number;
  opacity: number;
}

/**
 * 逆向 Porter-Duff source-over 叠加方程：把目标透明度分配到
 * 由宽到窄的每一层短划线上，叠加后呈现连续的锥形彗尾。
 */
function buildTaperSteps({
  lengths,
  headWidth,
  tailWidth,
  headOpacity,
  power,
}: {
  lengths: number[];
  headWidth: number;
  tailWidth: number;
  headOpacity: number;
  power: number;
}): Step[] {
  const steps: Step[] = [];
  let cumAlpha = 0;
  const count = lengths.length;
  for (let i = count - 1; i >= 0; i -= 1) {
    const d = count > 1 ? i / (count - 1) : 0;
    const width = Number((headWidth + (tailWidth - headWidth) * d ** 0.85).toFixed(2));
    const targetAlpha = headOpacity * (1 - d * 0.92) ** power;
    const layerAlpha = (targetAlpha - cumAlpha) / (1 - cumAlpha);
    cumAlpha = targetAlpha;
    steps.push({
      length: lengths[i],
      width,
      opacity: Number(Math.max(0.004, Math.min(1, layerAlpha)).toFixed(4)),
    });
  }
  return steps;
}

const ALL_LENGTHS = Array.from({ length: 26 }, (_, i) => i + 1);
const BLOOM_STEPS = buildTaperSteps({
  lengths: ALL_LENGTHS.filter((_, idx) => idx % 2 === 1),
  headWidth: 9,
  tailWidth: 2.2,
  headOpacity: 0.36,
  power: 2.1,
});
const ARC_STEPS = buildTaperSteps({
  lengths: ALL_LENGTHS,
  headWidth: 2.5,
  tailWidth: 0.35,
  headOpacity: 0.96,
  power: 2.35,
});

function RibbonLayer({ step, gradient }: { step: Step; gradient: string }) {
  return (
    <path
      className="ribbon-path"
      d={FIGURE_8_PATH}
      pathLength={100}
      stroke={`url(#${gradient})`}
      strokeWidth={step.width}
      strokeOpacity={step.opacity}
      strokeLinecap="round"
      strokeDasharray={`${step.length} ${Number((100 - step.length).toFixed(2))}`}
      strokeDashoffset={step.length}
      style={{ "--ribbon-start": `${step.length}px` } as CSSProperties}
    />
  );
}

/** Hero 背景：26 层锥形光带 + 同步轨道彗头，纯 SVG/CSS，无第三方动画库。 */
export function HeroRibbon() {
  const uid = useId().replace(/[:]/g, "");
  const gradient = `${uid}-ribbon`;
  const blur = `${uid}-blur`;

  return (
    <div className="hero-ribbon" aria-hidden>
      <svg viewBox="0 0 552 269" fill="none">
        <defs>
          <linearGradient id={gradient} x1="0" y1="134" x2="552" y2="134" gradientUnits="userSpaceOnUse">
            <stop stopColor="var(--caustic-mint)" />
            <stop offset="0.34" stopColor="var(--caustic-cyan)" />
            <stop offset="0.66" stopColor="var(--accent-primary)" />
            <stop offset="1" stopColor="var(--caustic-lilac)" />
          </linearGradient>
          <filter id={blur} x="-30%" y="-60%" width="160%" height="220%">
            <feGaussianBlur stdDeviation="16" />
          </filter>
        </defs>

        {/* 静态底环：原站的大号白色 8 字，给彗尾提供可见轨迹 */}
        <path
          d={FIGURE_8_PATH}
          stroke="var(--ribbon-base)"
          strokeWidth="34"
          strokeLinecap="round"
          fill="none"
        />
        <path
          d={FIGURE_8_PATH}
          stroke="var(--ribbon-edge)"
          strokeWidth="1.2"
          fill="none"
        />

        <g filter={`url(#${blur})`} opacity="0.5">
          {BLOOM_STEPS.map((s, i) => (
            <RibbonLayer key={`b${i}`} step={s} gradient={gradient} />
          ))}
        </g>

        <g>
          {ARC_STEPS.map((s, i) => (
            <RibbonLayer key={`a${i}`} step={s} gradient={gradient} />
          ))}
        </g>

        <circle r="4.2" fill="var(--surface-fg)" opacity="0.85">
          <animateMotion dur="9s" repeatCount="indefinite" path={FIGURE_8_PATH} />
        </circle>
      </svg>
    </div>
  );
}
