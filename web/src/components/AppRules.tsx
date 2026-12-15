import { useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  Check,
  Layers,
  ListFilter,
  Minus,
  Plus,
  RefreshCw,
  Search,
  Terminal,
  Trash2,
  Undo2,
  Unlink,
  X,
} from "lucide-react";
import {
  Button,
  Chip,
  Empty,
  Glyph,
  Input,
  Modal,
  Segmented,
  Select,
  Tip,
  cx,
} from "../stitch/components/ui";
import type {
  AppEntry,
  ConnectionsSummary,
  ProcessBundle,
  ProcessInfo,
} from "../lib/api";

type Verdict = "proxy" | "direct";

const signature = (list: AppEntry[]) =>
  list
    .map((a) => `${a.name}:${a.direct ? 1 : 0}`)
    .sort()
    .join("|");

export function diffApps(saved: AppEntry[], draft: AppEntry[]) {
  const before = new Map(saved.map((a) => [a.name, a.direct]));
  const after = new Map(draft.map((a) => [a.name, a.direct]));
  const added = draft.filter((a) => !before.has(a.name));
  const removed = saved.filter((a) => !after.has(a.name)).map((a) => a.name);
  const changed = draft.filter((a) => before.has(a.name) && before.get(a.name) !== a.direct);
  return { added, removed, changed, total: added.length + removed.length + changed.length };
}

export function AppRules({
  apps,
  processes,
  bundles,
  connSummary,
  onRefreshRunning,
  onApply,
  onInspectProcess,
  onDisconnectProcess,
  applying,
}: {
  apps: AppEntry[];
  processes: ProcessInfo[];
  bundles: ProcessBundle[];
  connSummary: ConnectionsSummary | null;
  onRefreshRunning: () => void;
  onApply: (apps: AppEntry[], summary: string) => Promise<boolean>;
  onInspectProcess: (procName: string) => void;
  onDisconnectProcess: (procName: string) => Promise<void>;
  applying: boolean;
}) {
  const [draft, setDraft] = useState<AppEntry[]>(apps);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<"all" | "proxy" | "direct">("all");
  const [newName, setNewName] = useState("");
  const [newMode, setNewMode] = useState<Verdict>("proxy");
  const [pick, setPick] = useState("");
  const [confirm, setConfirm] = useState(false);

  const lastSig = useRef<string | null>(null);
  useEffect(() => {
    const sig = signature(apps);
    if (sig === lastSig.current) return;
    lastSig.current = sig;
    setDraft(apps);
  }, [apps]);

  const saved = apps;
  const changed = useMemo(() => diffApps(saved, draft), [saved, draft]);

  useEffect(() => {
    if (!changed.total) lastSig.current = signature(saved);
  }, [changed.total, saved]);

  const counts = useMemo(() => {
    const proxy = draft.filter((a) => !a.direct).length;
    return { proxy, direct: draft.length - proxy };
  }, [draft]);

  const procMetaMap = useMemo(() => {
    const map = new Map<string, ProcessInfo>();
    for (const p of processes) {
      map.set(p.name, p);
    }
    return map;
  }, [processes]);

  const visible = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return draft.filter((a) => {
      if (filter === "proxy" && a.direct) return false;
      if (filter === "direct" && !a.direct) return false;
      if (needle) {
        const meta = procMetaMap.get(a.name);
        const hay = `${a.name} ${meta?.display_name ?? ""} ${meta?.exe ?? ""}`.toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
  }, [draft, q, filter, procMetaMap]);

  const patch = (name: string, direct: boolean) =>
    setDraft((d) => d.map((a) => (a.name === name ? { ...a, direct } : a)));

  const remove = (name: string) => setDraft((d) => d.filter((a) => a.name !== name));

  const add = (name: string, direct: boolean) => {
    const n = name.trim();
    if (!n) return;
    setDraft((d) => (d.some((a) => a.name === n) ? d : [...d, { name: n, direct }]));
  };

  const applyBundle = (bundle: ProcessBundle) => {
    setDraft((prev) => {
      const next = [...prev];
      const existing = new Set(next.map((a) => a.name));
      for (const appName of bundle.apps) {
        if (!existing.has(appName)) {
          next.push({ name: appName, direct: bundle.direct });
          existing.add(appName);
        }
      }
      return next;
    });
  };

  const runningLeft = useMemo(
    () => processes.filter((p) => !draft.some((a) => a.name === p.name)),
    [processes, draft],
  );

  const diffText = useMemo(() => {
    const bits: string[] = [];
    if (changed.added.length) {
      bits.push(
        `新增 ${changed.added.map((a) => a.name + (a.direct ? "(直连)" : "(代理)")).join("、")}`,
      );
    }
    if (changed.removed.length) bits.push(`删除 ${changed.removed.join("、")}`);
    if (changed.changed.length) {
      bits.push(
        `改向 ${changed.changed
          .map((a) => `${a.name}→${a.direct ? "直连" : "代理"}`)
          .join("、")}`,
      );
    }
    return bits;
  }, [changed]);

  const submitNew = () => {
    add(newName, newMode === "direct");
    setNewName("");
  };

  return (
    <section className="card">
      <div className="card-head">
        <Glyph icon={ListFilter} progress={Math.min(100, 24 + counts.proxy * 3)} />
        <div className="card-head-main">
          <h2 className="card-title">进程分流规则</h2>
          <p className="card-desc">实时关联活跃连接与 exe 路径，改动后热重载生效</p>
        </div>
        <div className="card-head-aside">
          <Chip tone="good" dot>
            代理 {counts.proxy}
          </Chip>
          <Chip tone="warning" dot>
            直连 {counts.direct}
          </Chip>
        </div>
      </div>

      <div className="rule-toolbar">
        <div style={{ flex: 1, minWidth: 170 }}>
          <Input
            icon={Search}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="搜索进程名或可执行路径"
            aria-label="搜索进程"
          />
        </div>
        <Segmented<"all" | "proxy" | "direct">
          label="按规则筛选"
          small
          value={filter}
          onChange={setFilter}
          options={[
            { value: "all", label: "全部" },
            { value: "proxy", label: "代理" },
            { value: "direct", label: "直连" },
          ]}
        />
        <span className="node-toolbar-note">
          {visible.length} / {draft.length}
        </span>
      </div>

      {bundles.length ? (
        <div className="v2-bundle-row" style={{ padding: "0 18px 10px" }}>
          <span className="inline-note" style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
            <Layers size={12} /> 快捷模板:
          </span>
          {bundles.map((b) => (
            <Tip key={b.id} label={`${b.description}: ${b.apps.join(", ")}`}>
              <Button size="xs" variant="ghost" onClick={() => applyBundle(b)}>
                + {b.title}
              </Button>
            </Tip>
          ))}
        </div>
      ) : null}

      <div className="rule-scroll">
        {!visible.length ? (
          <Empty
            icon={Terminal}
            title={draft.length ? "没有匹配的进程" : "清单是空的"}
            desc={
              draft.length
                ? "换个关键词或筛选条件。"
                : "从下方「运行中的程序」里挑一个加入，或使用上方快捷模板。"
            }
          />
        ) : (
          visible.map((a) => {
            const dirty = !saved.some((s) => s.name === a.name && s.direct === a.direct);
            const meta = procMetaMap.get(a.name);
            const liveCount = connSummary?.by_process?.[a.name]?.count ?? meta?.active_conns ?? 0;
            const truncated = meta?.truncated || a.name.length === 15;
            const tipText = [
              meta?.display_name && meta.display_name !== a.name ? `程序: ${meta.display_name}` : "",
              meta?.exe ? `路径: ${meta.exe}` : "",
              meta?.cmdline ? `参数: ${meta.cmdline}` : "",
              truncated ? "Linux comm 15 字符截断，写入规则必须保持原名" : "",
            ]
              .filter(Boolean)
              .join("\n");

            return (
              <div key={a.name} className={cx("rule-row", dirty && "is-dirty")}>
                <span className="rule-dot" data-direct={String(a.direct)} />
                <span className="rule-name" title={tipText || a.name}>
                  {a.name}
                  {meta?.display_name && meta.display_name !== a.name ? (
                    <span className="muted" style={{ fontSize: 11, marginLeft: 6 }}>
                      ({meta.display_name})
                    </span>
                  ) : null}
                </span>
                {truncated ? (
                  <Tip label="Linux 内核 comm 最长 15 字节；规则写入此精确名称方可命中">
                    <span className="v2-mini-badge v2-mini-badge--warn">15B截断</span>
                  </Tip>
                ) : null}
                {liveCount > 0 ? (
                  <>
                    <button
                      type="button"
                      className="v2-mini-badge v2-mini-badge--active"
                      onClick={() => onInspectProcess(a.name)}
                      title={`查看 ${a.name} 的 ${liveCount} 条实时连接`}
                    >
                      <Activity size={10} />
                      {liveCount} 连接
                    </button>
                    <Tip label={`一键断开 ${a.name} 的全部活跃连接`}>
                      <Button
                        size="xs"
                        variant="ghost"
                        aria-label={`断开 ${a.name} 连接`}
                        onClick={() => void onDisconnectProcess(a.name)}
                      >
                        <Unlink size={11} />
                      </Button>
                    </Tip>
                  </>
                ) : (
                  <Tip label={`查看 ${a.name} 诊断信息与内核日志`}>
                    <Button
                      size="xs"
                      variant="ghost"
                      aria-label={`诊断 ${a.name}`}
                      onClick={() => onInspectProcess(a.name)}
                    >
                      <Activity size={11} />
                    </Button>
                  </Tip>
                )}
                {dirty ? <span className="dirty-tag">待应用</span> : null}
                <Segmented<"proxy" | "direct">
                  label={`${a.name} 的走向`}
                  small
                  value={a.direct ? "direct" : "proxy"}
                  onChange={(v) => patch(a.name, v === "direct")}
                  options={[
                    { value: "proxy", label: "代理", tone: "good" },
                    { value: "direct", label: "直连", tone: "warning" },
                  ]}
                />
                <Tip label={`从清单移除 ${a.name}`}>
                  <Button
                    size="xs"
                    variant="ghost"
                    className="rule-remove"
                    aria-label={`移除 ${a.name}`}
                    onClick={() => remove(a.name)}
                  >
                    <Trash2 size={12} />
                  </Button>
                </Tip>
              </div>
            );
          })
        )}
      </div>

      <div className="rule-add">
        <div className="rule-add-row">
          <Input
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") submitNew();
            }}
            placeholder="进程名，例如 chrome"
            aria-label="新进程名"
            className="mono"
          />
          <Segmented<"proxy" | "direct">
            label="新进程走向"
            small
            value={newMode}
            onChange={setNewMode}
            options={[
              { value: "proxy", label: "代理", tone: "good" },
              { value: "direct", label: "直连", tone: "warning" },
            ]}
          />
          <Button
            size="sm"
            icon={Plus}
            onClick={submitNew}
            disabled={!newName.trim() || draft.some((a) => a.name === newName.trim())}
          >
            添加
          </Button>
        </div>

        <div className="rule-add-row">
          <Select
            value={pick}
            onChange={(e) => setPick(e.target.value)}
            aria-label="从运行中的程序选择"
            style={{ flex: 1, minWidth: 200 }}
          >
            <option value="">从运行中的程序选择…（{runningLeft.length}，有连接优先）</option>
            {runningLeft.map((p) => {
              const live = connSummary?.by_process?.[p.name]?.count ?? p.active_conns ?? 0;
              const desc = p.display_name && p.display_name !== p.name ? ` · ${p.display_name}` : "";
              const badge = live > 0 ? ` [${live} 活跃连接]` : "";
              const trunc = p.truncated ? " [15B]" : "";
              return (
                <option key={p.name} value={p.name}>
                  {p.name}
                  {desc}
                  {badge}
                  {trunc}
                </option>
              );
            })}
          </Select>
          <Button
            size="sm"
            icon={Plus}
            disabled={!pick}
            onClick={() => {
              add(pick, false);
              setPick("");
            }}
          >
            加入
          </Button>
          <Button size="sm" variant="ghost" icon={RefreshCw} onClick={onRefreshRunning}>
            刷新
          </Button>
        </div>
      </div>

      <div className="apply-bar">
        {changed.total ? (
          <>
            <span className="apply-diff">
              <Minus size={12} style={{ color: "var(--warning)" }} />
              <b>{changed.total} 处改动</b>
              <span className="diff-text">{diffText.join(" · ")}</span>
            </span>
            <div className="apply-actions">
              <Button size="sm" variant="ghost" icon={Undo2} onClick={() => setDraft(saved)}>
                撤销
              </Button>
              <Button size="sm" variant="glow" icon={Check} onClick={() => setConfirm(true)}>
                应用并热重载
              </Button>
            </div>
          </>
        ) : (
          <span className="inline-note">
            没有待应用的改动 · 切换「代理 / 直连」或增删进程后在这里应用
          </span>
        )}
      </div>

      <Modal
        open={confirm}
        onClose={() => setConfirm(false)}
        title="确认应用改动？"
        desc="将写入进程清单并热重载 mihomo，即时生效、不重启服务。"
        footer={
          <>
            <Button size="sm" variant="ghost" icon={X} onClick={() => setConfirm(false)}>
              取消
            </Button>
            <Button
              size="sm"
              variant="glow"
              icon={Check}
              loading={applying}
              onClick={async () => {
                const ok = await onApply(draft, diffText.join(" · "));
                if (ok) setConfirm(false);
              }}
            >
              确认应用
            </Button>
          </>
        }
      >
        <div className="diff-box">
          {diffText.map((t) => (
            <div key={t}>{t}</div>
          ))}
        </div>
      </Modal>
    </section>
  );
}
