import type { TFunction } from "i18next";
import { Loader2, RefreshCw } from "lucide-react";
import { useId, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { FloatingSelect, type FloatingSelectOption } from "@/components/ui/floating-select";
import { Switch } from "@/components/ui/switch";
import { useNow } from "@/hooks/useNow";
import { formatDateTime, formatRelativeTime } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { parseServerTimestamp } from "@/lib/serverTimestamp";

/** The intervals a schedule kept in hours offers. */
const SCHEDULE_INTERVAL_HOURS = [1, 6, 12, 24, 48, 168];

function hoursLabel(hours: number, t: TFunction) {
  return hours % 24 === 0
    ? t("subscriptions.schedule.days", { count: hours / 24 })
    : t("subscriptions.schedule.hours", { count: hours });
}

/** The offered intervals in hours, with `current` among them when it is another one. */
export function scheduleHourOptions(current: number, t: TFunction): FloatingSelectOption[] {
  const hours = SCHEDULE_INTERVAL_HOURS.includes(current)
    ? SCHEDULE_INTERVAL_HOURS
    : [...SCHEDULE_INTERVAL_HOURS, current].sort((left, right) => left - right);
  return hours.map((value) => ({ value: String(value), label: hoursLabel(value, t) }));
}

/**
 * How one shared workflow of Discover runs, in the same shape on each settings
 * tab: what a run does and the way to start one, then its schedule rows, then
 * when it runs next and how it last went.
 */
export function ScheduleCard({
  title,
  description,
  action,
  status,
  children,
}: {
  title: string;
  description: string;
  action?: ReactNode;
  /** `ScheduleNextRun` and the latest run. */
  status: ReactNode;
  children?: ReactNode;
}) {
  const headingId = useId();
  return (
    <section className="min-w-0 rounded-lg border bg-card" aria-labelledby={headingId}>
      <div className="flex flex-wrap items-start justify-between gap-3 px-4 py-3">
        <div className="min-w-0 flex-1 basis-36 space-y-1">
          <h2 id={headingId} className="text-sm font-semibold">
            {title}
          </h2>
          <p className="text-xs text-muted-foreground">{description}</p>
        </div>
        {action}
      </div>
      {children && <div className="divide-y border-t px-4">{children}</div>}
      <div className="grid gap-1.5 border-t px-4 py-3">{status}</div>
    </section>
  );
}

/** Starts a run now, from the corner of its schedule card. */
export function ScheduleRunButton({
  label,
  busy,
  disabled = false,
  onClick,
}: {
  label: string;
  busy: boolean;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Button size="sm" variant="outline" className="shrink-0" disabled={busy || disabled} onClick={onClick}>
      {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
      {label}
    </Button>
  );
}

/** One setting of a schedule: its name, then its control at the end of the row. */
export function ScheduleRow({
  label,
  hint,
  toggle = false,
  children,
}: {
  label: string;
  hint?: ReactNode;
  /** The control is a switch, which the label toggles too. */
  toggle?: boolean;
  children: ReactNode;
}) {
  const Row = toggle ? "label" : "div";
  return (
    <Row className="flex min-h-12 min-w-0 items-center justify-between gap-4 py-1.5 text-sm">
      <span className="min-w-0">
        {label}
        {hint && <span className="block text-xs text-muted-foreground">{hint}</span>}
      </span>
      <span className="shrink-0">{children}</span>
    </Row>
  );
}

/**
 * Whether a schedule runs by itself, and how often. Both save as they change;
 * the interval waits for the switch, since it means nothing while that is off.
 */
export function ScheduleIntervalRows({
  automatic,
  interval,
  options,
  name = "",
  disabled,
  onAutomaticChange,
  onIntervalChange,
}: {
  automatic: boolean;
  interval: number;
  options: FloatingSelectOption[];
  /** What the schedule belongs to, where one panel holds several. */
  name?: string;
  disabled: boolean;
  onAutomaticChange: (automatic: boolean) => void;
  onIntervalChange: (interval: number) => void;
}) {
  const { t } = useTranslation();
  const accessible = (label: string) => (name ? `${label} · ${name}` : label);
  const automaticLabel = t("subscriptions.schedule.automatic");
  const intervalLabel = t("subscriptions.schedule.interval");
  return (
    <>
      <ScheduleRow label={automaticLabel} toggle>
        <Switch
          checked={automatic}
          disabled={disabled}
          aria-label={accessible(automaticLabel)}
          onCheckedChange={onAutomaticChange}
        />
      </ScheduleRow>
      <ScheduleRow label={intervalLabel}>
        <FloatingSelect
          value={String(interval)}
          options={options}
          ariaLabel={accessible(intervalLabel)}
          disabled={disabled || !automatic}
          onValueChange={(value) => onIntervalChange(Number(value))}
          className="w-36"
        />
      </ScheduleRow>
    </>
  );
}

/**
 * When a schedule runs next, in the line form of a latest run. A time that has
 * passed belongs to a run about to start, or one waiting for another to end.
 */
export function ScheduleNextRun({ label, at }: { label: string; at: string | null }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const next = parseServerTimestamp(at);
  const now = useNow(Boolean(next), 30_000);
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-xs" role="group" aria-label={label}>
      <span className="shrink-0 text-muted-foreground">{label}</span>
      {next ? (
        <time dateTime={next.toISOString()} title={formatDateTime(next, resolvedLocale)}>
          {next.getTime() <= now ? t("subscriptions.schedule.due") : formatRelativeTime(next, resolvedLocale, now)}
        </time>
      ) : (
        <span className="text-muted-foreground">{t("subscriptions.schedule.off")}</span>
      )}
    </div>
  );
}
