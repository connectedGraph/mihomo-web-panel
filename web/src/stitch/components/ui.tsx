import {
  useEffect,
  useId,
  useRef,
  useState,
  type ButtonHTMLAttributes,
  type CSSProperties,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
} from "react";
import { createPortal } from "react-dom";
import {
  Check,
  Info,
  Loader2,
  X,
  type LucideIcon,
} from "lucide-react";

export const cx = (...parts: Array<string | false | null | undefined>) =>
  parts.filter(Boolean).join(" ");

/* ------------------------------------------------------------------ 标签 */

export type Tone = "neutral" | "accent" | "good" | "warning" | "critical";

export function Chip({
  tone = "neutral",
  dot,
  children,
  solid,
  className,
}: {
  tone?: Tone;
  dot?: boolean;
  children: ReactNode;
  solid?: boolean;
  className?: string;
}) {
  return (
    <span
      className={cx(
        "chip",
        solid && "chip--solid",
        tone !== "neutral" && `chip--${tone}`,
        className,
      )}
    >
      {dot ? <i className="dot" aria-hidden /> : null}
      {children}
    </span>
  );
}

export function Dot({ tone }: { tone: "good" | "warning" | "critical" | "accent" | "idle" }) {
  return <i className={`dot dot--${tone}`} aria-hidden />;
}

/* ------------------------------------------------------------------ 图形标 */

export function Glyph({ icon: Icon, progress = 72 }: { icon: LucideIcon; progress?: number }) {
  return (
    <span className="glyph" style={{ "--glyph-progress": progress } as CSSProperties}>
      <svg viewBox="0 0 50 50" aria-hidden>
        <circle className="glyph-track" cx="25" cy="25" r="22" fill="none" strokeWidth="1.4" />
        <circle
          className="glyph-arc"
          cx="25"
          cy="25"
          r="22"
          fill="none"
          strokeWidth="1.8"
          pathLength={100}
          strokeLinecap="round"
          transform="rotate(-90 25 25)"
        />
      </svg>
      <span className="glyph-icon">
        <Icon size={19} strokeWidth={1.7} />
      </span>
    </span>
  );
}

/* ------------------------------------------------------------------ 按钮 */

type Variant = "default" | "ghost" | "ink" | "danger" | "glow";
type Size = "md" | "sm" | "xs";

export function Button({
  variant = "default",
  size = "md",
  icon: Icon,
  loading,
  block,
  children,
  className,
  disabled,
  type = "button",
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: Variant;
  size?: Size;
  icon?: LucideIcon;
  loading?: boolean;
  block?: boolean;
}) {
  const cls = cx(
    "btn",
    variant !== "default" && `btn--${variant}`,
    size !== "md" && `btn--${size}`,
    block && "btn--block",
    className,
  );
  const iconNode = loading ? (
    <Loader2 size={size === "xs" ? 11 : 13} className="spin" />
  ) : Icon ? (
    <Icon size={size === "xs" ? 11 : 13} strokeWidth={1.9} />
  ) : null;
  return (
    <button type={type} className={cls} disabled={disabled || loading} {...rest}>
      {variant === "glow" && children ? (
        <>
          {iconNode}
          <span>{children}</span>
        </>
      ) : (
        <>
          {iconNode}
          {children}
        </>
      )}
    </button>
  );
}

export function IconButton({
  icon: Icon,
  label,
  className,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & { icon: LucideIcon; label: string }) {
  return (
    <button type="button" className={cx("icon-btn", className)} aria-label={label} title={label} {...rest}>
      <Icon size={16} strokeWidth={1.8} />
    </button>
  );
}

export function Tip({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className="tip" data-tip={label}>
      {children}
    </span>
  );
}

/* ------------------------------------------------------------------ 段控 */

export interface SegOption<T extends string> {
  value: T;
  label: string;
  tone?: "good" | "warning";
}

export function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
  small,
  elevated,
}: {
  value: T;
  options: Array<SegOption<T>>;
  onChange: (v: T) => void;
  label: string;
  small?: boolean;
  elevated?: boolean;
}) {
  return (
    <div className={cx("seg", small && "seg--sm", elevated && "seg--elevated")} role="group" aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          className="seg-btn"
          data-tone={o.tone}
          aria-pressed={value === o.value}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

/* ------------------------------------------------------------------ 输入 */

export function Input({
  icon: Icon,
  className,
  ...rest
}: InputHTMLAttributes<HTMLInputElement> & { icon?: LucideIcon }) {
  return (
    <label className={cx("field", className)}>
      {Icon ? <Icon size={13} strokeWidth={1.8} /> : null}
      <input className="input" {...rest} />
    </label>
  );
}

export function Select({
  className,
  children,
  ...rest
}: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select className={cx("select", className)} {...rest}>
      {children}
    </select>
  );
}

/* ------------------------------------------------------------------ 空态 */

export function Empty({
  icon: Icon,
  title,
  desc,
  action,
}: {
  icon: LucideIcon;
  title: string;
  desc?: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty">
      <Icon size={22} strokeWidth={1.6} />
      <div className="empty-title">{title}</div>
      {desc ? <div className="empty-desc">{desc}</div> : null}
      {action}
    </div>
  );
}

/* ------------------------------------------------------------------ 弹窗 */

export function Modal({
  open,
  onClose,
  title,
  desc,
  footer,
  children,
  width = 480,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  desc?: string;
  footer?: ReactNode;
  children: ReactNode;
  width?: number;
}) {
  const titleId = useId();
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = prev;
    };
  }, [open, onClose]);

  if (!open) return null;
  return createPortal(
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" style={{ width }} role="dialog" aria-modal="true" aria-labelledby={titleId}>
        <div className="modal-head">
          <div style={{ flex: 1, minWidth: 0 }}>
            <h2 className="modal-title" id={titleId}>
              {title}
            </h2>
            {desc ? <p className="modal-desc">{desc}</p> : null}
          </div>
          <IconButton icon={X} label="关闭" onClick={onClose} />
        </div>
        <div className="modal-body">{children}</div>
        {footer ? <div className="modal-foot">{footer}</div> : null}
      </div>
    </div>,
    document.body,
  );
}

/* ------------------------------------------------------------------ Toast */

export interface ToastItem {
  id: number;
  text: string;
  tone: "ok" | "err" | "info";
  sticky: boolean;
}

let toastSeq = 0;
let toastItems: ToastItem[] = [];
const toastListeners = new Set<(items: ToastItem[]) => void>();

const emitToasts = () => {
  for (const l of toastListeners) l(toastItems);
};

function push(text: string, tone: ToastItem["tone"], sticky: boolean) {
  const item: ToastItem = { id: ++toastSeq, text, tone, sticky };
  toastItems = [...toastItems, item];
  emitToasts();
  if (!sticky) window.setTimeout(() => dismiss(item.id), 4200);
  return item.id;
}

export const toast = (text: string, tone: ToastItem["tone"] = "info") => push(text, tone, false);
export const toastSticky = (text: string, tone: ToastItem["tone"] = "info") => push(text, tone, true);

export function dismiss(id: number) {
  toastItems = toastItems.filter((t) => t.id !== id);
  emitToasts();
}

export function Toaster() {
  const [items, setItems] = useState<ToastItem[]>(toastItems);
  useEffect(() => {
    const listener = (next: ToastItem[]) => setItems(next);
    toastListeners.add(listener);
    listener(toastItems);
    return () => {
      toastListeners.delete(listener);
    };
  }, []);

  if (!items.length) return null;
  return createPortal(
    <div className="toast-stack" role="status" aria-live="polite">
      {items.map((t) => {
        const Icon = t.tone === "ok" ? Check : t.tone === "err" ? X : Info;
        return (
          <div className="toast" key={t.id} data-tone={t.tone}>
            <Icon className="toast-icon" size={14} strokeWidth={2} />
            <span className="toast-text">{t.text}</span>
            <button type="button" className="toast-close" aria-label="关闭提示" onClick={() => dismiss(t.id)}>
              <X size={12} />
            </button>
          </div>
        );
      })}
    </div>,
    document.body,
  );
}

/* ------------------------------------------------------------------ 滚动 */

/** 顶栏在 44px 处悬浮、16px 处还原，带回差避免边界抖动。 */
export function useScrolled() {
  const [scrolled, setScrolled] = useState(false);
  const state = useRef(false);

  useEffect(() => {
    let raf = 0;
    const update = () => {
      raf = 0;
      const y = window.scrollY;
      state.current = state.current ? y > 16 : y > 44;
      setScrolled(state.current);
    };
    const onScroll = () => {
      if (!raf) raf = window.requestAnimationFrame(update);
    };
    update();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      if (raf) window.cancelAnimationFrame(raf);
      window.removeEventListener("scroll", onScroll);
    };
  }, []);

  return scrolled;
}
