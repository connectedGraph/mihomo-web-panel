/** 面板通用的人类可读格式化。 */

const UNITS = ["B", "KB", "MB", "GB", "TB"];

/** 速率：1.2 MB/s */
export function rate(bytes: number | null | undefined): string {
  const v = Number(bytes) || 0;
  if (v < 1024) return `${v.toFixed(0)} B/s`;
  let n = v;
  let i = 0;
  while (n >= 1024 && i < UNITS.length - 1) {
    n /= 1024;
    i += 1;
  }
  return `${n.toFixed(n < 10 ? 2 : 1)} ${UNITS[i]}/s`;
}

/** 容量：1.2 MB */
export function size(bytes: number | null | undefined): string {
  const v = Number(bytes) || 0;
  if (v < 1024) return `${v} B`;
  let n = v;
  let i = 0;
  while (n >= 1024 && i < UNITS.length - 1) {
    n /= 1024;
    i += 1;
  }
  return `${n.toFixed(n < 10 ? 2 : 1)} ${UNITS[i]}`;
}

/** 相对时间：刚刚 / 12 分钟前 / 3 小时 20 分前 */
export function ago(epochSec: number | null | undefined): string {
  if (!epochSec) return "";
  const s = Math.max(0, Date.now() / 1000 - epochSec);
  if (s < 60) return "刚刚";
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`;
  if (s < 86400) {
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    return `${h} 小时${m ? ` ${m} 分` : ""}前`;
  }
  return `${Math.floor(s / 86400)} 天前`;
}

/** 时钟：14:03:22 */
export function clock(epochSec: number | null | undefined): string {
  if (!epochSec) return "";
  return new Date(epochSec * 1000).toLocaleTimeString("zh-CN", { hour12: false });
}
