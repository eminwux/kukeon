import type { ButtonHTMLAttributes, ReactNode } from "react";
import { Icon, type IconName } from "./icons.js";

// Button (#1950): primary, secondary (the default) and danger (#1435), in three sizes taken from the
// --control-* tokens. The icon-only form needs a label: it is the accessible name and the tooltip.
export type ButtonVariant = "primary" | "secondary" | "danger";
export type ButtonSize = "sm" | "md" | "lg";
type Base = Omit<ButtonHTMLAttributes<HTMLButtonElement>, "children" | "aria-label"> & {
  variant?: ButtonVariant;
  size?: ButtonSize;
  // busy disables the button and swaps its icon for the pending glyph while an action runs.
  busy?: boolean;
  icon?: IconName;
};
export type ButtonProps = Base & ({ children: ReactNode; label?: never } | { icon: IconName; label: string; children?: never });

export function buttonClass({ variant = "secondary", size = "md", iconOnly = false, className = "" }: { variant?: ButtonVariant; size?: ButtonSize; iconOnly?: boolean; className?: string }) {
  return ["button", `button-${variant}`, `button-${size}`, iconOnly ? "button-icon" : "", className].filter(Boolean).join(" ");
}

export function Button({ variant, size, busy = false, icon, label, className, disabled, type = "button", children, ...rest }: ButtonProps) {
  const iconOnly = label !== undefined;
  return <button {...rest} type={type} className={buttonClass({ variant, size, iconOnly, className })} disabled={disabled || busy} aria-busy={busy || undefined}
    {...iconOnly ? { "aria-label": label, "data-tooltip": label } : {}}>
    {icon && <Icon name={busy ? "pending" : icon} />}{children}
  </button>;
}
