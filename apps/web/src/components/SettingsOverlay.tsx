import { useEffect, type ReactNode } from "react";
import { Icon } from "./Icon";
import { useLocale } from "../i18n/Locale";

// The desktop settings window: an overlay with a close button; Escape and a
// click on the backdrop close it.
export function SettingsOverlay({ onClose, children, label, closeLabel }: { onClose: () => void; children: ReactNode; label?: string; closeLabel?: string }) {
  const { m } = useLocale();
  label ??= m.settings.title;
  closeLabel ??= m.settings.close;
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      const target = event.target;
      // Text fields keep Escape for themselves; switches and buttons do not.
      if ((target instanceof HTMLInputElement && !["checkbox", "radio", "range", "button"].includes(target.type)) ||
        target instanceof HTMLTextAreaElement || target instanceof HTMLSelectElement) return;
      onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return <div className="settings-overlay" onMouseDown={(event) => {
    if (event.button === 0 && event.target === event.currentTarget) onClose();
  }}>
    <div className="settings-window" role="dialog" aria-modal="true" aria-label={label}>
      <button type="button" className="settings-close" title={closeLabel} aria-label={closeLabel} autoFocus onClick={onClose}><Icon name="close" /></button>
      {children}
    </div>
  </div>;
}

export function SettingToggle({ title, description, checked, disabled, onChange }: {
  title: string; description: string; checked: boolean; disabled?: boolean; onChange: (value: boolean) => void;
}) {
  return <div className="setting-toggle">
    <div><strong>{title}</strong>{description && <p>{description}</p>}</div>
    <label className="switch"><input type="checkbox" aria-label={title} checked={checked} disabled={disabled}
      onChange={(event) => onChange(event.target.checked)} /><span /></label>
  </div>;
}

export function SensitivitySlider({ id, max = 1, label, description, value, disabled, onChange, onCommit }: {
  id: string; max?: number; label: string; description: string; value: number; disabled: boolean;
  onChange: (value: number) => void; onCommit: (value: number) => void;
}) {
  const commit = (value: string) => onCommit(Number(value));
  return <div className={`sensitivity-setting slider-setting ${disabled ? "disabled" : ""}`}>
    <div><label className="setting-label" htmlFor={id}>{label}</label>
      <output htmlFor={id}>{Math.round(value * 100)}%</output>
    </div>
    {description && <p>{description}</p>}
    <input id={id} aria-label={label} type="range" min="0" max={max} step="0.01" value={value} disabled={disabled}
      onChange={(event) => onChange(Number(event.target.value))}
      onPointerUp={(event) => commit(event.currentTarget.value)}
      onKeyUp={(event) => commit(event.currentTarget.value)} />
  </div>;
}

export function PreviewButton({ start, label }: { start: () => Promise<unknown>; label: string }) {
  return <div className="monitor-setting">
    <button type="button" className="monitor-button" onClick={() => void start()}><Icon name="sound" />{label}</button>
  </div>;
}
