import { useCallback, useEffect, useState } from "react";
import {
  Activity,
  RefreshCw,
  Search,
  Terminal,
  Trash2,
  Unlink,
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
  toast,
} from "../stitch/components/ui";
import {
  apiRequest,
  type ConnectionsV2Resp,
  type LogEntry,
} from "../lib/api";
import { size } from "../lib/format";

function formatDur(sec: number) {
  if (sec < 60) return `${sec}s`;
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  if (m < 60) return `${m}m${s}s`;
  return `${Math.floor(m / 60)}h${m % 60}m`;
}

export function ConnectionsPanel({
  initialProcess = "",
  asModal = false,
  open = true,
  onClose,
}: {
  initialProcess?: string;
  asModal?: boolean;
  open?: boolean;
  onClose?: () => void;
}) {
  const [tab, setTab] = useState<"conns" | "logs">("conns");
  const [procFilter, setProcFilter] = useState(initialProcess);
  const [search, setSearch] = useState("");
  const [data, setData] = useState<ConnectionsV2Resp | null>(null);
  const [loading, setLoading] = useState(false);
  const [closing, setClosing] = useState(false);

  const [logLevel, setLogLevel] = useState("info");
  const [logs, setLogs] = useState<LogEntry[]>([]);

  useEffect(() => {
    setProcFilter(initialProcess);
  }, [initialProcess]);

  const load = useCallback(async () => {
    if (asModal && !open) return;
    setLoading(true);
    try {
      const qs = new URLSearchParams();
      if (procFilter) qs.set("process", procFilter);
      if (search.trim()) qs.set("q", search.trim());
      const res = await apiRequest<ConnectionsV2Resp>(
        `/api/v2/connections${qs.toString() ? `?${qs.toString()}` : ""}`,
        "GET",
      );
      setData(res);
    } catch (e) {
      toast(`读取连接失败：${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setLoading(false);
    }
  }, [procFilter, search, asModal, open]);

  useEffect(() => {
    void load();
  }, [load]);

  // 实时内核日志流（仅在切换到日志标签且面板打开时连接）
  useEffect(() => {
    if ((asModal && !open) || tab !== "logs") return;
    const qs = new URLSearchParams({ level: logLevel });
    if (procFilter) qs.set("process", procFilter);
    if (search.trim()) qs.set("q", search.trim());

    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const url = `${proto}//${window.location.host}/api/v2/logs?${qs.toString()}`;
    const ws = new WebSocket(url);
    ws.onmessage = (ev) => {
      try {
        const entry = JSON.parse(String(ev.data)) as LogEntry;
        setLogs((prev) => [...prev.slice(-199), entry]);
      } catch {
        /* 忽略非法帧 */
      }
    };
    return () => ws.close();
  }, [asModal, open, tab, logLevel, procFilter, search]);

  const closeByFilter = async (target: { id?: string; process?: string; all?: boolean }) => {
    setClosing(true);
    try {
      const qs = new URLSearchParams();
      if (target.id) qs.set("id", target.id);
      else if (target.process) qs.set("process", target.process);
      else if (target.all) qs.set("all", "1");
      const res = await apiRequest<{ ok: boolean; closed: number }>(
        `/api/v2/connections?${qs.toString()}`,
        "DELETE",
      );
      toast(`✔ 已断开 ${res.closed < 0 ? "全部" : `${res.closed} 条`}连接`, "ok");
      await load();
    } catch (e) {
      toast(`✘ 断链失败：${e instanceof Error ? e.message : String(e)}`, "err");
    } finally {
      setClosing(false);
    }
  };

  const inner = (
    <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
      <div className="rule-toolbar" style={{ padding: 0 }}>
        <Segmented<"conns" | "logs">
          label="诊断视图切换"
          small
          value={tab}
          onChange={setTab}
          options={[
            { value: "conns", label: "活跃连接" },
            { value: "logs", label: "实时内核日志" },
          ]}
        />
        <Select
          value={procFilter}
          onChange={(e) => setProcFilter(e.target.value)}
          aria-label="按进程筛选连接"
          style={{ minWidth: 160 }}
        >
          <option value="">全部进程 ({data?.total_count ?? 0})</option>
          {(data?.by_process ?? []).map((p) => (
            <option key={p.process} value={p.process}>
              {p.process} ({p.count})
            </option>
          ))}
        </Select>
        <div style={{ flex: 1, minWidth: 150 }}>
          <Input
            icon={Search}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="过滤域名 / IP / 规则 / 节点"
          />
        </div>
        {tab === "conns" ? (
          <>
            <Button size="sm" variant="ghost" icon={RefreshCw} loading={loading} onClick={load}>
              刷新
            </Button>
            {procFilter ? (
              <Button
                size="sm"
                variant="danger"
                icon={Unlink}
                loading={closing}
                onClick={() => void closeByFilter({ process: procFilter })}
              >
                断开 {procFilter}
              </Button>
            ) : (
              <Button
                size="sm"
                variant="danger"
                icon={Trash2}
                loading={closing}
                disabled={!data?.total_count}
                onClick={() => void closeByFilter({ all: true })}
              >
                断开全部
              </Button>
            )}
          </>
        ) : (
          <Select
            value={logLevel}
            onChange={(e) => {
              setLogs([]);
              setLogLevel(e.target.value);
            }}
            aria-label="日志级别"
          >
            <option value="info">info</option>
            <option value="warning">warning</option>
            <option value="error">error</option>
            <option value="debug">debug</option>
          </Select>
        )}
      </div>

      {tab === "conns" ? (
        !data?.connections?.length ? (
          <Empty
            icon={Activity}
            title="暂无匹配连接"
            desc={data?.error ? `查询出错：${data.error}` : "当前筛选条件下没有活跃网络连接"}
          />
        ) : (
          <div className="v2-conn-table-wrap">
            <table className="v2-conn-table">
              <thead>
                <tr>
                  <th>进程</th>
                  <th>目标地址</th>
                  <th>命中规则</th>
                  <th>代理链</th>
                  <th>上行 / 下行</th>
                  <th>时长</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {data.connections.slice(0, 150).map((c) => (
                  <tr key={c.id}>
                    <td className="mono">{c.process}</td>
                    <td className="mono">
                      {c.host || c.dest_ip}
                      {c.dest_port ? `:${c.dest_port}` : ""}
                      <span className="muted" style={{ marginLeft: 6, fontSize: 10 }}>
                        {c.network.toUpperCase()}
                      </span>
                    </td>
                    <td>
                      <Chip>{`${c.rule}${c.rule_payload ? `(${c.rule_payload})` : ""}`}</Chip>
                    </td>
                    <td className="mono" style={{ fontSize: 11 }}>
                      {c.chains.slice().reverse().join(" → ")}
                    </td>
                    <td className="mono">
                      ↑ {size(c.upload)} / ↓ {size(c.download)}
                    </td>
                    <td className="mono">{formatDur(c.duration_sec)}</td>
                    <td>
                      <Button
                        size="xs"
                        variant="ghost"
                        aria-label="关闭此连接"
                        onClick={() => void closeByFilter({ id: c.id })}
                      >
                        <Unlink size={11} />
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      ) : (
        <div className="v2-log-box">
          {!logs.length ? (
            <div className="muted" style={{ display: "flex", alignItems: "center", gap: 6 }}>
              <Terminal size={13} /> 等待内核推送 {logLevel} 日志流…
            </div>
          ) : (
            logs.map((l, idx) => (
              <div key={`${l.time}-${idx}`}>
                <span className="muted">[{l.type}]</span> {l.payload}
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );

  if (asModal) {
    return (
      <Modal
        open={open}
        onClose={onClose ?? (() => {})}
        width={920}
        title={procFilter ? `进程连接诊断 · ${procFilter}` : "实时连接与内核日志诊断"}
        desc="排查规则命中、代理出口链与残留长连接；可直接按进程或单连接断链"
      >
        {inner}
      </Modal>
    );
  }

  return (
    <section className="card">
      <div className="card-head">
        <Glyph icon={Activity} progress={data?.total_count ? 82 : 25} />
        <div className="card-head-main">
          <h2 className="card-title">连接诊断与实时日志</h2>
          <p className="card-desc">查看每个进程的网络目标、命中规则与代理链，支持单进程一键断链</p>
        </div>
        <div className="card-head-aside">
          <Chip tone="accent" dot>
            {data?.count ?? 0} / {data?.total_count ?? 0} 连接
          </Chip>
        </div>
      </div>
      <div className="card-body">{inner}</div>
    </section>
  );
}
