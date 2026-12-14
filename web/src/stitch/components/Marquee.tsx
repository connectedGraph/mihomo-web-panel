import type { AppEntry } from "../../lib/api";

function Belt({ apps, dir }: { apps: AppEntry[]; dir: "left" | "right" }) {
  const strip = (
    <div className="marquee-strip">
      {apps.map((a) => (
        <span className="app-pill" key={a.name}>
          <i className={`dot ${a.direct ? "dot--warning" : "dot--good"}`} aria-hidden />
          {a.name}
        </span>
      ))}
    </div>
  );
  return (
    <div className="marquee-belt" data-dir={dir}>
      {strip}
      {strip}
    </div>
  );
}

/** 清单概览：代理与直连两条反向无限轨道，悬停暂停。 */
export function AppMarquee({ apps }: { apps: AppEntry[] }) {
  const proxy = apps.filter((a) => !a.direct);
  const direct = apps.filter((a) => a.direct);
  if (!apps.length) return null;

  return (
    <div className="marquee" aria-label="进程分流清单概览">
      <div className="marquee-lane">
        <Belt apps={proxy.length ? proxy : direct} dir="left" />
      </div>
      <span className="marquee-label">proxy ⇄ direct</span>
      <div className="marquee-lane">
        <Belt apps={direct.length ? direct : proxy} dir="right" />
      </div>
    </div>
  );
}
