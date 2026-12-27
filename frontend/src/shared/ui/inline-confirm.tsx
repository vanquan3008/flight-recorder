import { dangerButtonClass, secondaryButtonClass } from "./styles";

type InlineConfirmProps = {
  confirming: boolean;
  pending?: boolean;
  label: string;
  confirmLabel: string;
  ariaLabel?: string;
  className?: string;
  onStart: () => void;
  onConfirm: () => void;
  onCancel: () => void;
};

/** Destructive action button paired with an inline two-step confirmation. */
export function InlineConfirm({ confirming, pending, label, confirmLabel, ariaLabel, className = "", onStart, onConfirm, onCancel }: InlineConfirmProps) {
  if (confirming) {
    return (
      <span className="inline-confirm inline-flex flex-wrap items-center gap-1.5">
        <button type="button" className={dangerButtonClass} disabled={pending} onClick={onConfirm}>{confirmLabel}</button>
        <button type="button" className={`button-secondary ${secondaryButtonClass}`} onClick={onCancel}>Cancel</button>
      </span>
    );
  }
  return <button type="button" className={`${dangerButtonClass} ${className}`.trim()} onClick={onStart} aria-label={ariaLabel}>{label}</button>;
}
