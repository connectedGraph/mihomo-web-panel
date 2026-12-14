import { useEffect, useMemo, useRef, useState } from "react";
import {
  Check,
  ListFilter,
  Minus,
  Plus,
  RefreshCw,
  Search,
  Terminal,
  Trash2,
  Undo2,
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
import type { AppEntry } from "../lib/api";

type Verdict = "proxy" | "direct";

/** 清单签名：名字 + 走向，用来判断服务端那份是否真的变化 */
const signature = (list: AppEntry[]) =>
  list
    .map((a) => `${a.name}:${a.direct ? 1 : 0}`)
    .sort()
    .join("|");

/** 比对外面已应用的清单与草稿，得出口语化差异 */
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
  running,
  onRefreshRunning,
  onApply,
  applying,
}: {
  apps: AppEntry[];
  running: string[];
  onRefreshRunning: () => void;
  onApply: (apps: AppEntry[], summary: string) => Promise<boolean>;
  applying: boolean;
}) {
  const [draft, setDraft] = useState<AppEntry[]>(apps);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<"all" | "proxy" | "direct">("all");
  const [newName, setNewName] = useState("");
  const [newMode, setNewMode] = useState<Verdict>("proxy");
  const [pick, setPick] = useState("");
  const [confirm, setConfirm] = useState(false);

  /* 服务端清单真的变化（应用成功或别处改过）才同步草稿，
     否则 15 秒轮询会冲掉用户尚未保存的改动。 */
  const lastSig = useRef<string | null>(null);
  useEffect(() => {
    const sig = signature(apps);
    if (sig === lastSig.current) return;
    lastSig.current = sig;
    setDraft(apps);
  }, [apps]);

  const saved = apps;
  const changed = useMemo(() => diffApps(saved, draft), [saved, draft]);

  /* 应用成功后让基线跟随，避免「待应用」标记滞留 */
  useEffect(() => {
    if (!changed.total) lastSig.current = signature(saved);
  }, [changed.total, saved]);

  const counts = useMemo(() => {
    const proxy = draft.filter((a) => !a.direct).length;
    return { proxy, direct: draft.length - proxy };
  }, [draft]);

  const visible = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return draft.filter((a) => {
      if (filter === "proxy" && a.direct) return false;
      if (filter === "direct" && !a.direct) return false;
      if (needle && !a.name.toLowerCase().includes(needle)) return false;
      return true;
    });
  }, [draft, q, filter]);

  const patch = (name: string, direct: boolean) =>
    setDraft((d) => d.map((a) => (a.name === name ? { ...a, direct } : a)));

  const remove = (name: string) => setDraft((d) => d.filter((a) => a.name !== name));

  const add = (name: string, direct: boolean) => {
    const n = name.trim();
    if (!n) return;
    setDraft((d) => (d.some((a) => a.name === n) ? d : [...d, { name: n, direct }]));
  };

  const runningLeft = useMemo(
    () => running.filter((n) => !draft.some((a) => a.name === n)),
    [running, draft],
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
          <p className="card-desc">写入进程清单文件，再热重载内核（不重启服务）</p>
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
            placeholder="搜索进程名"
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

      <div className="rule-scroll">
        {!visible.length ? (
          <Empty
            icon={Terminal}
            title={draft.length ? "没有匹配的进程" : "清单是空的"}
            desc={
              draft.length
                ? "换个关键词或筛选条件。"
                : "从下方「运行中的程序」里挑一个加入，或直接输入进程名。"
            }
          />
        ) : (
          visible.map((a) => {
            const dirty = !saved.some((s) => s.name === a.name && s.direct === a.direct);
            return (
              <div key={a.name} className={cx("rule-row", dirty && "is-dirty")}>
                <span className="rule-dot" data-direct={String(a.direct)} />
                <span className="rule-name" title={a.name}>
                  {a.name}
                </span>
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
            <option value="">从运行中的程序选择…（{runningLeft.length}）</option>
            {runningLeft.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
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
