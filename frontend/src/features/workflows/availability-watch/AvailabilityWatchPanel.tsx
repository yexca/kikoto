import { useState } from "react";
import { useTranslation } from "react-i18next";

import {
  ScheduleCard,
  scheduleHourOptions,
  ScheduleIntervalRows,
  ScheduleNextRun,
  ScheduleRow,
  ScheduleRunButton,
} from "@/components/settings/ScheduleCard";
import { Card, CardContent } from "@/components/ui/card";
import { FloatingSelect } from "@/components/ui/floating-select";
import { Skeleton } from "@/components/ui/skeleton";
import { toastFromError, useToast } from "@/components/ui/toast";
import type { AvailabilityWatchState } from "@/features/workflows/availability-watch/useAvailabilityWatch";
import { useWatchTargetActions } from "@/features/workflows/availability-watch/useWatchTargetActions";
import { LatestRunStatus } from "@/features/workflows/LatestRunStatus";
import { isActiveRunStatus } from "@/features/workflows/runPresentation";
import { useLatestRun } from "@/features/workflows/useLatestRun";
import { workflowCopy } from "@/features/workflows/workflowPageModel";
import { WorkflowMetadataErrorState } from "@/features/workflows/WorkflowPanelParts";
import { api, type AvailabilityWatch, type AvailabilityWatchSource } from "@/lib/api";

const AVAILABILITY_WATCH_CODE = "availability_watch";

/** A loading or failed shared watch, in place of the surface that needs it. */
export function AvailabilityWatchLoadState({ state }: { state: AvailabilityWatchState }) {
  if (state.loading) {
    return (
      <Card className="skeleton-reveal">
        <CardContent className="space-y-3 p-5">
          <Skeleton reveal className="h-6 w-48" />
          <Skeleton reveal className="h-32 w-full" />
        </CardContent>
      </Card>
    );
  }
  return (
    <WorkflowMetadataErrorState
      message={state.loadError || workflowCopy("availabilityWatchLoadFailed")}
      onRetry={state.retry}
    />
  );
}

/**
 * How the shared watch checks: its schedule, the source it looks in, and Check
 * now, in the form of the other settings tabs. The watch only monitors; Track
 * and Fetch are on the Watch view, which shares this watch state and its poll.
 */
export function AvailabilityWatchSettings({
  state,
  readOnly,
  onOpenRun,
}: {
  state: AvailabilityWatchState;
  /** Demo, or an account without `metadata:sync`, which every check needs. */
  readOnly: boolean;
  onOpenRun: (runId: number) => void;
}) {
  const { watch } = state;
  if (!watch) return <AvailabilityWatchLoadState state={state} />;
  return <AvailabilityWatchSchedule state={state} watch={watch} readOnly={readOnly} onOpenRun={onOpenRun} />;
}

/** Any healthy source, then each enabled compatible source; a saved source that is no longer listed stays selectable. */
function availabilityWatchSourceOptions(sources: AvailabilityWatchSource[], selectedId: number) {
  const options = [
    { value: "0", label: workflowCopy("anyHealthySource") },
    ...sources.map((source) => ({ value: String(source.id), label: source.displayName })),
  ];
  if (selectedId > 0 && !sources.some((source) => source.id === selectedId)) {
    options.push({ value: String(selectedId), label: `#${selectedId}` });
  }
  return options;
}

function AvailabilityWatchSchedule({
  state,
  watch,
  readOnly,
  onOpenRun,
}: {
  state: AvailabilityWatchState;
  watch: AvailabilityWatch;
  readOnly: boolean;
  onOpenRun: (runId: number) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [saving, setSaving] = useState(false);
  const { schedule } = watch;
  const latestRun = useLatestRun({ code: AVAILABILITY_WATCH_CODE, enabled: true, known: schedule?.latestRun });
  const actions = useWatchTargetActions({
    onChanged: () => void state.refresh().catch(() => undefined),
    onOpenRun,
  });
  const save = async (action: () => Promise<AvailabilityWatch>) => {
    setSaving(true);
    try {
      state.setWatch(await action());
    } catch (saveError) {
      toast.notify(toastFromError(saveError, t("subscriptions.schedule.saveFailed")));
    } finally {
      setSaving(false);
    }
  };
  const sourceId = watch.sourceId ?? 0;
  const disabled = readOnly || saving;
  return (
    <ScheduleCard
      title={t("subscriptions.schedule.check.title")}
      description={t("subscriptions.schedule.check.description")}
      action={
        !readOnly && (
          <ScheduleRunButton
            label={workflowCopy("watchView.checkNow")}
            busy={actions.busy === "check"}
            disabled={watch.targets.length === 0 || Boolean(latestRun && isActiveRunStatus(latestRun.status))}
            onClick={() => actions.check()}
          />
        )
      }
      status={
        <>
          {schedule && (
            <ScheduleNextRun
              label={t("subscriptions.schedule.check.next")}
              at={schedule.enabled ? schedule.nextRunAt : null}
            />
          )}
          <LatestRunStatus label={t("subscriptions.schedule.check.latest")} run={latestRun} onOpen={onOpenRun} />
          {schedule?.lastError && latestRun?.status !== "failed" && (
            <p className="text-xs text-warning-foreground">{t("subscriptions.schedule.needsAttention")}</p>
          )}
        </>
      }
    >
      {schedule && (
        <ScheduleIntervalRows
          automatic={schedule.enabled}
          interval={schedule.intervalHours}
          options={scheduleHourOptions(schedule.intervalHours, t)}
          disabled={disabled}
          onAutomaticChange={(enabled) => void save(() => api.updateAvailabilityWatchSchedule({ enabled }))}
          onIntervalChange={(intervalHours) => void save(() => api.updateAvailabilityWatchSchedule({ intervalHours }))}
        />
      )}
      <ScheduleRow
        label={workflowCopy("remoteSource")}
        hint={(watch.indexSources ?? []).length > 0 && workflowCopy("watchView.sourceHint")}
      >
        <FloatingSelect
          value={String(sourceId)}
          options={availabilityWatchSourceOptions(state.sources, sourceId)}
          ariaLabel={workflowCopy("remoteSource")}
          disabled={disabled}
          onValueChange={(value) => void save(() => api.updateAvailabilityWatch({ sourceId: Number(value) || null }))}
          className="w-44 sm:w-52"
        />
      </ScheduleRow>
    </ScheduleCard>
  );
}
