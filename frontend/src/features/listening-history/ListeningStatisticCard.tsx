import { type ReactNode } from "react";

import { Skeleton } from "@/components/ui/skeleton";

/** A report total with an optional derived figure and a meter for a share. */
export function ListeningStatisticCard({
  icon,
  label,
  value,
  failed,
  detail,
  meter,
}: {
  icon: ReactNode;
  label: string;
  value: string | null;
  /** The totals did not load, so a missing value is not on its way. */
  failed: boolean;
  detail?: string | null;
  /** A percentage shown as a thin meter under the value. */
  meter?: number;
}) {
  return (
    <div className="theme-card-surface flex min-w-0 flex-col gap-1 rounded-xl border bg-card px-4 py-3">
      <div className="flex min-w-0 items-center gap-2">
        <span className="shrink-0 text-primary [&>svg]:h-4 [&>svg]:w-4" aria-hidden="true">
          {icon}
        </span>
        <dt className="truncate text-xs text-muted-foreground">{label}</dt>
      </div>
      <dd className="truncate text-xl font-semibold">
        {value ?? (failed ? "–" : <Skeleton as="span" reveal className="inline-block h-6 w-20 align-middle" />)}
      </dd>
      {meter !== undefined && (
        <dd className="h-1 overflow-hidden rounded-full bg-primary/15" aria-hidden="true">
          <span className="block h-full rounded-full bg-primary" style={{ width: `${meter}%` }} />
        </dd>
      )}
      <dd className="min-h-4 truncate text-2xs text-muted-foreground">{detail}</dd>
    </div>
  );
}
