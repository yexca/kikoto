import { AlertCircle, AlertTriangle, CheckCircle2, Info } from "lucide-react";

export type StatusTone = "success" | "info" | "warning" | "error";

/** The icon of each status and its color, the one part of a toast or notice that carries the status. */
export const statusIcons = {
  success: { Icon: CheckCircle2, className: "text-success" },
  info: { Icon: Info, className: "text-info" },
  warning: { Icon: AlertTriangle, className: "text-warning" },
  error: { Icon: AlertCircle, className: "text-error" },
} as const satisfies Record<StatusTone, unknown>;
