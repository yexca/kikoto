import { Loader2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import {
  ScheduleCard,
  scheduleHourOptions,
  ScheduleIntervalRows,
  ScheduleNextRun,
  ScheduleRunButton,
} from "@/components/settings/ScheduleCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { toastFromError, useToast } from "@/components/ui/toast";
import { LatestRunStatus } from "@/features/workflows/LatestRunStatus";
import { isActiveRunStatus } from "@/features/workflows/runPresentation";
import { useLatestRun } from "@/features/workflows/useLatestRun";
import { formatDateTime } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import {
  api,
  type CreatorSubscription,
  type CreatorSubscriptionKind,
  type CreatorSubscriptionView,
  type IntervalSchedule,
  type IntervalSchedulePatch,
} from "@/lib/api";
import { createEffectScope, startLoad } from "@/lib/effectScope";
import { parseServerTimestamp } from "@/lib/serverTimestamp";

import { SUBSCRIPTION_REFRESH_CODE, subscriptionSubjectName, subscriptionSubjectPath } from "./subscriptionModel";

const kindOrder: CreatorSubscriptionKind[] = ["circle", "series", "voice"];

/**
 * The account's subscriptions and the shared refresh schedule. Each part
 * follows its own permission: the subscriptions are personal, the schedule and
 * its Refresh now belong to metadata sync. Demo changes nothing.
 */
export function SubscriptionManager({
  readOnly,
  canSubscribe,
  canManageSchedule,
  canOpenRuns,
  onOpenPath,
  onOpenRun,
}: {
  /** Demo shows the subscriptions and the schedule read-only. */
  readOnly: boolean;
  /** `favorites:write`: the account's subscriptions may be changed. */
  canSubscribe: boolean;
  /** `metadata:sync`: the shared schedule may be changed and run now. */
  canManageSchedule: boolean;
  /** `workflows:run`: the latest run shows its time and opens in Activity. */
  canOpenRuns: boolean;
  onOpenPath: (path: string) => void;
  onOpenRun: (runId: number) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [view, setView] = useState<CreatorSubscriptionView | null>(null);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState<number | null>(null);

  const load = useCallback(
    async (signal?: AbortSignal) => {
      try {
        setView(await api.listCreatorSubscriptions(signal));
        setError("");
      } catch (loadError) {
        if (!signal?.aborted)
          setError(loadError instanceof Error ? loadError.message : t("subscriptions.list.loadFailed"));
      }
    },
    [t],
  );

  useEffect(() => startLoad((signal) => load(signal)), [load]);

  // The schedule's own run state, which Refresh now waits on, is read again while a refresh is active.
  const refreshActive = Boolean(view?.schedule.latestRun && isActiveRunStatus(view.schedule.latestRun.status));
  useEffect(() => {
    if (!refreshActive) return;
    const scope = createEffectScope();
    const timer = window.setInterval(() => {
      if (!document.hidden) scope.load((signal) => load(signal));
    }, 5000);
    return () => {
      scope.cancel();
      window.clearInterval(timer);
    };
  }, [load, refreshActive]);

  if (!view) {
    return error ? (
      <div className="space-y-3 rounded-lg border border-error-border bg-error-surface p-4 text-sm" role="alert">
        <p className="text-error-foreground">{error}</p>
        <Button size="sm" variant="outline" onClick={() => void load()}>
          {t("common.retry")}
        </Button>
      </div>
    ) : (
      <div className="flex items-center gap-2 py-10 text-sm text-muted-foreground" role="status">
        <Loader2 className="h-4 w-4 animate-spin" />
        {t("subscriptions.list.loading")}
      </div>
    );
  }

  const demo = readOnly || view.demo;
  const editable = !demo && canSubscribe;
  const update = async (subscription: CreatorSubscription, watchAvailability: boolean) => {
    setBusyId(subscription.id);
    try {
      const updated = await api.updateCreatorSubscription(subscription.id, { watchAvailability });
      setView((current) =>
        current
          ? {
              ...current,
              subscriptions: current.subscriptions.map((item) => (item.id === updated.id ? updated : item)),
            }
          : current,
      );
    } catch (updateError) {
      toast.notify(toastFromError(updateError, t("subscriptions.button.updateFailed")));
    } finally {
      setBusyId(null);
    }
  };
  const remove = async (subscription: CreatorSubscription) => {
    setBusyId(subscription.id);
    try {
      await api.deleteCreatorSubscription(subscription.id);
      setView((current) =>
        current
          ? { ...current, subscriptions: current.subscriptions.filter((item) => item.id !== subscription.id) }
          : current,
      );
    } catch (removeError) {
      toast.notify(toastFromError(removeError, t("subscriptions.button.updateFailed")));
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="grid gap-6">
      <SubscriptionSchedulePanel
        schedule={view.schedule}
        editable={!demo && canManageSchedule}
        canOpenRuns={canOpenRuns}
        onSaved={(schedule) => setView((current) => (current ? { ...current, schedule } : current))}
        onOpenRun={onOpenRun}
      />
      {view.subscriptions.length === 0 ? (
        <p className="py-6 text-sm text-muted-foreground">{t("subscriptions.list.empty")}</p>
      ) : (
        kindOrder.map((kind) => {
          const items = view.subscriptions.filter((item) => item.kind === kind);
          if (items.length === 0) return null;
          return (
            <section key={kind} className="space-y-2" aria-labelledby={`subscriptions-${kind}`}>
              <h2 id={`subscriptions-${kind}`} className="text-sm font-semibold">
                {t(`subscriptions.list.kinds.${kind}`)}
              </h2>
              <ul className="divide-y rounded-lg border bg-card">
                {items.map((subscription) => (
                  <SubscriptionRow
                    key={subscription.id}
                    subscription={subscription}
                    editable={editable}
                    busy={busyId === subscription.id}
                    onOpenPath={onOpenPath}
                    onWatchChange={(checked) => void update(subscription, checked)}
                    onRemove={() => void remove(subscription)}
                  />
                ))}
              </ul>
            </section>
          );
        })
      )}
    </div>
  );
}

function SubscriptionRow({
  subscription,
  editable,
  busy,
  onOpenPath,
  onWatchChange,
  onRemove,
}: {
  subscription: CreatorSubscription;
  editable: boolean;
  busy: boolean;
  onOpenPath: (path: string) => void;
  onWatchChange: (checked: boolean) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const path = editable ? subscriptionSubjectPath(subscription) : null;
  const name = subscriptionSubjectName(subscription);
  const synced = parseServerTimestamp(subscription.catalogSyncedAt);
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2.5">
      <div className="min-w-[14rem] flex-1">
        <div className="flex min-w-0 items-center gap-2">
          {path ? (
            <a
              href={path}
              className="truncate font-medium hover:underline"
              onClick={(event) => {
                event.preventDefault();
                onOpenPath(path);
              }}
            >
              {name}
            </a>
          ) : (
            <span className="truncate font-medium">{name}</span>
          )}
          <Badge variant={subscription.status === "active" ? "success" : "warning"} className="shrink-0">
            {t(`subscriptions.list.status.${subscription.status}`)}
          </Badge>
        </div>
        <p className="truncate text-xs text-muted-foreground">
          {subscription.kind === "series" && subscription.circleName ? `${subscription.circleName} · ` : ""}
          {synced
            ? t("subscriptions.list.catalogSynced", { time: formatDateTime(synced, resolvedLocale) })
            : t("subscriptions.list.catalogNeverSynced")}
        </p>
      </div>
      <div className="ml-auto flex items-center gap-2">
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t("subscriptions.watchAvailability")}
          <Switch
            checked={subscription.watchAvailability}
            disabled={!editable || busy}
            aria-label={t("subscriptions.list.watchFor", { name })}
            onCheckedChange={onWatchChange}
          />
        </label>
        <Button size="sm" variant="ghost" disabled={!editable || busy} onClick={onRemove}>
          {t("subscriptions.button.unsubscribe")}
        </Button>
      </div>
    </li>
  );
}

/** The shared refresh: when it runs by itself, Refresh now, and how it last went. */
function SubscriptionSchedulePanel({
  schedule,
  editable,
  canOpenRuns,
  onSaved,
  onOpenRun,
}: {
  schedule: IntervalSchedule;
  editable: boolean;
  canOpenRuns: boolean;
  onSaved: (schedule: IntervalSchedule) => void;
  onOpenRun: (runId: number) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [saving, setSaving] = useState(false);
  const [running, setRunning] = useState(false);

  const save = async (patch: IntervalSchedulePatch) => {
    setSaving(true);
    try {
      onSaved(await api.updateCreatorSubscriptionSchedule(patch));
    } catch (saveError) {
      toast.notify(toastFromError(saveError, t("subscriptions.schedule.saveFailed")));
    } finally {
      setSaving(false);
    }
  };
  const runNow = async () => {
    setRunning(true);
    try {
      const run = await api.runCreatorSubscriptionRefresh();
      onSaved({ ...schedule, latestRun: { id: run.runId, status: run.status } });
      toast.notify({
        kind: "success",
        message: t("subscriptions.schedule.refresh.queued"),
        ...(canOpenRuns
          ? { actionLabel: t("subscriptions.actions.viewRun"), onAction: () => onOpenRun(run.runId) }
          : {}),
      });
    } catch (runError) {
      toast.notify(toastFromError(runError, t("subscriptions.schedule.refresh.runFailed")));
    } finally {
      setRunning(false);
    }
  };

  const active = Boolean(schedule.latestRun && isActiveRunStatus(schedule.latestRun.status));
  const latestRun = useLatestRun({
    code: SUBSCRIPTION_REFRESH_CODE,
    enabled: canOpenRuns,
    known: schedule.latestRun
      ? {
          ...schedule.latestRun,
          // The schedule's last run is the previous run's time while a new one is active.
          at: active ? null : schedule.lastRunAt,
        }
      : null,
  });
  return (
    <ScheduleCard
      title={t("subscriptions.schedule.refresh.title")}
      description={t("subscriptions.schedule.refresh.description")}
      action={
        editable && (
          <ScheduleRunButton
            label={t("subscriptions.schedule.refresh.runNow")}
            busy={running}
            disabled={active}
            onClick={() => void runNow()}
          />
        )
      }
      status={
        <>
          <ScheduleNextRun
            label={t("subscriptions.schedule.refresh.next")}
            at={schedule.enabled ? schedule.nextRunAt : null}
          />
          <LatestRunStatus
            label={t("subscriptions.schedule.refresh.latest")}
            run={latestRun}
            onOpen={canOpenRuns ? onOpenRun : undefined}
          />
          {schedule.lastError && latestRun?.status !== "failed" && (
            <p className="text-xs text-warning-foreground">{t("subscriptions.schedule.needsAttention")}</p>
          )}
        </>
      }
    >
      <ScheduleIntervalRows
        automatic={schedule.enabled}
        interval={schedule.intervalHours}
        options={scheduleHourOptions(schedule.intervalHours, t)}
        disabled={!editable || saving}
        onAutomaticChange={(enabled) => void save({ enabled })}
        onIntervalChange={(intervalHours) => void save({ intervalHours })}
      />
    </ScheduleCard>
  );
}
