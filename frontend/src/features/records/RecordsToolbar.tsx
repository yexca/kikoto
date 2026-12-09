import type { TFunction } from "i18next";
import { AlertTriangle, Check, ChevronRight, Clapperboard, Folder, Loader2, RefreshCw } from "lucide-react";
import type { MouseEvent } from "react";
import { useTranslation } from "react-i18next";

import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { formatDateTime } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import type { RecordAsset, RecordRoot } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { openWorkflowPath, workflowRunPath } from "@/lib/workflowLinks";

import { RecordContinuePicker } from "./RecordContinuePicker";
import type { RecordCrumb } from "./recordsLocation";
import type { RecordScanState } from "./useRecordScan";

const crumbButton =
  "flex min-h-11 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted sm:min-h-9";

const separator = <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/70" aria-hidden="true" />;

/**
 * The folder path from the root on one line; every step but the current
 * folder opens it. Below the root, which shows only its icon, a phone keeps
 * the parent and the current folder and a wide layout the last four steps;
 * the folders between fold into a menu. Names truncate instead of scrolling.
 */
export function RecordBreadcrumb({
  trail,
  phone,
  onOpenCrumb,
}: {
  trail: readonly RecordCrumb[];
  phone: boolean;
  /** The index of the trail step to open; -1 opens the root. */
  onOpenCrumb: (index: number) => void;
}) {
  const { t } = useTranslation();
  const rootName = t("nav.record");
  const shown = phone ? 2 : 4;
  const hiddenCount = Math.max(0, trail.length - shown);
  const name = (step: RecordCrumb) => step.name || t("records.unknownFolder");
  return (
    <nav aria-label={t("records.breadcrumb")} className="min-w-0 flex-1">
      <ol className="flex min-w-0 items-center gap-0.5 text-sm">
        <li className="flex shrink-0 items-center">
          {trail.length === 0 ? (
            <span aria-current="page" className="flex min-h-11 items-center gap-1.5 px-1.5 font-semibold sm:min-h-9">
              <Clapperboard className="h-4 w-4 text-primary" aria-hidden="true" />
              {rootName}
            </span>
          ) : (
            <button
              type="button"
              className={cn(crumbButton, "w-9 justify-center px-0")}
              aria-label={rootName}
              title={rootName}
              onClick={() => onOpenCrumb(-1)}
            >
              <Clapperboard className="h-4 w-4" aria-hidden="true" />
            </button>
          )}
        </li>
        {hiddenCount > 0 && (
          <li className="flex shrink-0 items-center gap-0.5">
            {separator}
            <ActionMenu
              sheet={phone}
              quiet
              label={t("records.hiddenFolders", { count: hiddenCount })}
              buttonLabel={t("records.hiddenFolders", { count: hiddenCount })}
              buttonLabelClassName="hidden"
              triggerClassName="h-8 w-8 text-muted-foreground"
              subject={{ title: t("records.breadcrumb") }}
              items={trail.slice(0, hiddenCount).map((step, index) => ({
                key: `${step.id}-${index}`,
                label: name(step),
                icon: <Folder className="h-4 w-4" />,
                onSelect: () => onOpenCrumb(index),
              }))}
            />
          </li>
        )}
        {trail.slice(hiddenCount).map((step, offset) => {
          const index = hiddenCount + offset;
          const current = index === trail.length - 1;
          return (
            <li
              key={`${step.id}-${index}`}
              // The current folder keeps its room; the folders above it truncate first.
              className={cn("flex min-w-0 items-center gap-0.5", current ? "shrink" : "min-w-14 max-w-[40%] shrink")}
            >
              {separator}
              {current ? (
                <span
                  aria-current="page"
                  className="min-h-11 min-w-0 truncate px-1.5 font-semibold leading-[2.75rem] sm:min-h-9 sm:leading-9"
                  title={name(step)}
                >
                  {name(step)}
                </span>
              ) : (
                <button type="button" className={crumbButton} title={name(step)} onClick={() => onOpenCrumb(index)}>
                  <span className="truncate">{name(step)}</span>
                </button>
              )}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

function scanStatusText(t: TFunction, scan: RecordScanState) {
  switch (scan.status) {
    case "running":
      return scan.found > 0
        ? t("records.scanStatus.runningFound", { count: scan.found })
        : t("records.scanStatus.running");
    case "probing":
      return scan.total > 0
        ? t("records.scanStatus.probing", { done: scan.done, total: scan.total })
        : t("records.scanStatus.probingQueued");
    case "queueing":
    case "queued":
    case "finished":
    case "failed":
      return t(`records.scanStatus.${scan.status}`);
    default:
      return "";
  }
}

function lastScannedText(t: TFunction, root: RecordRoot, locale: ReturnType<typeof useLocale>["resolvedLocale"]) {
  const time = root.lastScannedAt ? formatDateTime(root.lastScannedAt, locale) : "";
  return time ? t("records.scanStatus.lastScanned", { time }) : t("records.scanStatus.neverScanned");
}

/**
 * What the record workflows are doing, while a scan or a media details run is
 * queued, running, or just ended. It opens that run on Workflows for an
 * account that may see the run; phones show only its icon.
 */
function RecordScanStatus({ scan, canOpenRun }: { scan: RecordScanState; canOpenRun: boolean }) {
  const { t } = useTranslation();
  if (scan.status === "idle") return null;
  const text = scanStatusText(t, scan);
  const failed = scan.status === "failed";
  const icon = failed ? (
    <AlertTriangle className="h-4 w-4 shrink-0" aria-hidden="true" />
  ) : scan.status === "finished" ? (
    <Check className="h-4 w-4 shrink-0" aria-hidden="true" />
  ) : (
    <Loader2 className="h-4 w-4 shrink-0 animate-spin" aria-hidden="true" />
  );
  const tone = failed ? "text-error-foreground" : "text-muted-foreground";
  const content = (
    <>
      {icon}
      <span className="hidden sm:inline">{text}</span>
    </>
  );
  const runId = "runId" in scan ? scan.runId : undefined;
  if (canOpenRun && runId !== undefined) {
    const path = workflowRunPath(runId);
    const openRun = (event: MouseEvent<HTMLAnchorElement>) => {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      openWorkflowPath(path);
    };
    return (
      <p role="status" className="flex">
        <a
          href={path}
          title={text}
          aria-label={text}
          className={`flex min-h-[var(--control-icon-size)] min-w-[var(--control-icon-size)] items-center justify-center gap-1.5 rounded-md px-1.5 text-xs transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted ${tone}`}
          onClick={openRun}
        >
          {content}
        </a>
      </p>
    );
  }
  return (
    <p
      role="status"
      title={text}
      aria-label={text}
      className={`flex min-h-[var(--control-icon-size)] items-center gap-1.5 px-1.5 text-xs ${tone}`}
    >
      {content}
    </p>
  );
}

/** Single-row header: breadcrumb on the left; scan status, Continue watching, and Refresh on the right. */
export function RecordsToolbar({
  trail,
  root,
  continueAssets,
  phone,
  refreshing,
  canOpenRun,
  scan,
  onOpenCrumb,
  onOpenContinue,
  onRefresh,
}: {
  trail: readonly RecordCrumb[];
  root: RecordRoot;
  continueAssets: readonly RecordAsset[];
  phone: boolean;
  refreshing: boolean;
  /** Whether the account may open a workflow run on Workflows. */
  canOpenRun: boolean;
  scan: RecordScanState;
  onOpenCrumb: (index: number) => void;
  onOpenContinue: (video: RecordAsset) => void;
  onRefresh: () => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();

  return (
    <div className="flex items-center gap-2">
      <RecordBreadcrumb trail={trail} phone={phone} onOpenCrumb={onOpenCrumb} />
      <div className="flex shrink-0 items-center gap-2">
        <RecordScanStatus scan={scan} canOpenRun={canOpenRun} />
        <RecordContinuePicker assets={continueAssets} phone={phone} onOpen={onOpenContinue} />
        <Button
          variant="toolbar"
          size="icon"
          aria-label={t("records.refresh")}
          title={`${t("records.refresh")}\n${lastScannedText(t, root, resolvedLocale)}`}
          disabled={refreshing}
          onClick={onRefresh}
        >
          <RefreshCw className={`h-4 w-4 ${refreshing ? "animate-spin" : ""}`} aria-hidden="true" />
        </Button>
      </div>
    </div>
  );
}
