import { useMemo, useState } from "react";
import { Gauge, Loader2, Server, Waypoints } from "lucide-react";
import { Button, Dot, Empty, Glyph, Segmented, Tip, cx } from "../stitch/components/ui";
import { api, type DelayResp } from "../lib/api";

type Tone = "good" | "warning" | "critical";

function toneOf(ms: number): Tone {
  if (ms < 300) return "good";
  if (ms < 800) return "warning";
  return "critical";
}

const TONE_COLOR: Record<Tone, string> = {
  good: "var(--good)",
  warning: "var(--warning)",
  critical: "var(--critical)",
};

/**
 * 节点列表。
 * filter 来自 etc/config.py 的 NODE_FILTER（正则字符串），用来把常看的节点
 * 收成一屏；留空即显示 SELECT 组全部条目。正则写错时按「不过滤」处理。
 */
export function NodeList({
  nodes,
  select,
  onSelect,
  filter,
  filterLabel,
}: {
  nodes: string[];
  select?: string;
  onSelect: (name: string) => void;
  filter?: string;
  filterLabel?: string;
}) {
  const [showAll, setShowAll] = useState(false);
  const [lat, setLat] = useState<Record<string, number | "err">>({});
  const [testing, setTesting] = useState<Set<string>>(new Set());
  const [testingAll, setTestingAll] = useState(false);

  const filterRe = useMemo(() => {
    if (!filter?.trim()) return null;
    try {
      return new RegExp(filter);
    } catch {
      return null;
    }
  }, [filter]);

  const matches = useMemo(
    () => (n: string) => (filterRe ? filterRe.test(n) : true),
    [filterRe],
  );

  const visible = useMemo(
    () => (filterRe && !showAll ? nodes.filter(matches) : nodes),
    [nodes, showAll, filterRe, matches],
  );

  const groups = useMemo(() => {
    if (!filterRe) return [{ key: "all", label: "全部节点", items: visible }];
    const label = filterLabel?.trim() || "常用";
    if (!showAll) return [{ key: "preferred", label: `${label}节点`, items: visible }];
    const out: Array<{ key: string; label: string; items: string[] }> = [];
    const pick = (key: string, name: string, test: (n: string) => boolean) => {
      const items = nodes.filter(test);
      if (items.length) out.push({ key, label: name, items });
    };
    pick("preferred", `${label}节点`, (n) => matches(n));
    pick(
      "policy",
      "策略组",
      (n) => !matches(n) && /选择|故障|负载|自动|select|fallback|url-test|load-balance/i.test(n),
    );
    pick(
      "other",
      "其它",
      (n) => !matches(n) && !/选择|故障|负载|自动|select|fallback|url-test|load-balance/i.test(n),
    );
    return out;
  }, [nodes, showAll, visible, filterRe, filterLabel, matches]);

  const measure = async (names: string[]) => {
    setTesting((prev) => new Set([...prev, ...names]));
    await Promise.all(
      names.map(async (n) => {
        try {
          const r = await api<DelayResp>("/api/delay", { name: n });
          const v = r.delay ?? r.meanDelay;
          setLat((prev) => ({ ...prev, [n]: typeof v === "number" ? v : "err" }));
        } catch {
          setLat((prev) => ({ ...prev, [n]: "err" }));
        } finally {
          setTesting((prev) => {
            const next = new Set(prev);
            next.delete(n);
            return next;
          });
        }
      }),
    );
  };

  const testAll = async () => {
    setTestingAll(true);
    await measure(visible);
    setTestingAll(false);
  };

  const preferredCount = useMemo(
    () => (filterRe ? nodes.filter(matches).length : nodes.length),
    [nodes, filterRe, matches],
  );

  return (
    <section className="card">
      <div className="card-head">
        <Glyph icon={Waypoints} progress={visible.length ? 68 : 24} />
        <div className="card-head-main">
          <h2 className="card-title">节点</h2>
          <p className="card-desc">点“使用”即切换；延迟由内核的 generate_204 探针测量</p>
        </div>
        <div className="card-head-aside">
          <Button size="sm" icon={Gauge} loading={testingAll} onClick={testAll} disabled={!visible.length}>
            全部测速
          </Button>
        </div>
      </div>

      <div className="node-toolbar">
        {filterRe ? (
          <Segmented<"preferred" | "all">
            label="节点显示范围"
            small
            value={showAll ? "all" : "preferred"}
            onChange={(v) => setShowAll(v === "all")}
            options={[
              { value: "preferred", label: filterLabel?.trim() || "常用" },
              { value: "all", label: "全部条目" },
            ]}
          />
        ) : (
          <span className="control-label">SELECT 组全部节点</span>
        )}
        <span className="node-toolbar-note">
          {filterRe
            ? `${preferredCount} 个匹配 · ${nodes.length} 项总计`
            : `${nodes.length} 项总计`}
        </span>
      </div>

      <div className="node-scroll">
        {!nodes.length ? (
          <Empty icon={Server} title="拿不到节点列表" desc="内核没在运行，或 external-controller 不通。" />
        ) : (
          groups.map((g) => (
            <div key={g.key}>
              {filterRe && showAll ? <div className="node-group-label">{g.label}</div> : null}
              {g.items.map((n) => {
                const isCur = n === select;
                const v = lat[n];
                const tone = typeof v === "number" ? toneOf(v) : null;
                return (
                  <div key={n} className={cx("node-row", isCur && "is-current")}>
                    <Dot tone={isCur ? "accent" : "idle"} />
                    <span className="node-name" title={n}>
                      {n}
                    </span>

                    {isCur ? <span className="node-current-mark">当前</span> : null}

                    <div className="node-lat">
                      {testing.has(n) ? (
                        <Loader2 size={12} className="spin subtle" />
                      ) : v === "err" ? (
                        <span className="node-lat-num" data-tone="critical">
                          失败
                        </span>
                      ) : typeof v === "number" ? (
                        <>
                          <span className="node-lat-num" data-tone={tone ?? undefined}>
                            {v} ms
                          </span>
                          <span
                            className="lat-track"
                            style={{ color: TONE_COLOR[tone ?? "good"] }}
                            title={`${v} ms`}
                          >
                            <span style={{ width: `${Math.min(100, Math.max(6, v / 10))}%` }} />
                          </span>
                        </>
                      ) : (
                        <span className="node-lat-num subtle">—</span>
                      )}
                    </div>

                    <div className="node-actions">
                      {!isCur ? (
                        <Tip label={`切到 ${n}`}>
                          <Button size="xs" variant="ghost" onClick={() => onSelect(n)}>
                            使用
                          </Button>
                        </Tip>
                      ) : null}
                      <Tip label={`测速 ${n}`}>
                        <Button
                          size="xs"
                          variant="ghost"
                          aria-label={`测速 ${n}`}
                          onClick={() => void measure([n])}
                        >
                          <Gauge size={11} strokeWidth={2} />
                        </Button>
                      </Tip>
                    </div>
                  </div>
                );
              })}
            </div>
          ))
        )}
      </div>

      <div className="card-foot">
        <span className="inline-note">
          延迟为单次探测结果，仅作横向比较；节点过滤规则见 <code className="inline-code">NODE_FILTER</code>。
        </span>
      </div>
    </section>
  );
}
