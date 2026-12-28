import type { TFunction } from "i18next";
import {
  AlertTriangle,
  Check,
  ChevronRight,
  Clapperboard,
  Folder,
  Info,
  LayoutGrid,
  List as ListIcon,
  Loader2,
} from "lucide-react";
import type { MouseEvent } from "react";
import { useTranslation } from "react-i18next";

import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import type { RecordAsset } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { openWorkflowPath, workflowRunPath } from "@/lib/workflowLinks";

import { RecordContinuePicker } from "./RecordContinuePicker";
import type { RecordCrumb } from "./recordsLocation";
import type { RecordViewMode } from "./recordViewMode";
import type { RecordScanState } from "./useRecordScan";

const crumbButton =
  "flex min-h-9 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted";

/** How many of the folders above the open one the path names; the ones before them fold into a menu. */
const shownFolders = 3;

const separator = <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/70" aria-hidden="true" />;

/**
 * The folders above the open one, from the root, on one line; each opens it.
 * At the root it names the root. Below the root, which shows only its icon,
 * it keeps the last three folders; the folders between fold into a menu.
 * Names truncate instead of scrolling: the open folder is named in full by
 * the heading under it.
 */
function RecordBreadcrumb({
  trail,
  onOpenCrumb,
}: {
  trail: readonly RecordCrumb[];
  /** The index of the trail step to open; -1 opens the root. */
  onOpenCrumb: (index: number) => void;
}) {
  const { t } = useTranslation();
  const rootName = t("nav.record");
  // The open folder is the heading, so the path ends with its parent.
  const above = trail.slice(0, -1);
  const hiddenCount = Math.max(0, above.length - shownFolders);
  const name = (step: RecordCrumb) => step.name || t("records.unknownFolder");
  return (
    <nav aria-label={t("records.breadcrumb")} className="min-w-0 flex-1">
      <ol className="flex min-w-0 items-center gap-0.5 text-sm">
        <li className="flex shrink-0 items-center">
          {trail.length === 0 ? (
            <span aria-current="page" className="flex min-h-9 items-center gap-1.5 px-1.5 font-semibold">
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
              quiet
              label={t("records.hiddenFolders", { count: hiddenCount })}
              buttonLabel={t("records.hiddenFolders", { count: hiddenCount })}
              buttonLabelClassName="hidden"
              triggerClassName="h-8 w-8 text-muted-foreground"
              subject={{ title: t("records.breadcrumb") }}
              items={above.slice(0, hiddenCount).map((step, index) => ({
                key: `${step.id}-${index}`,
                label: name(step),
                icon: <Folder className="h-4 w-4" />,
                onSelect: () => onOpenCrumb(index),
              }))}
            />
          </li>
        )}
        {above.slice(hiddenCount).map((step, offset) => {
          const index = hiddenCount + offset;
          return (
            <li key={`${step.id}-${index}`} className="flex min-w-14 max-w-[40%] shrink items-center gap-0.5">
              {separator}
              <button type="button" className={crumbButton} title={name(step)} onClick={() => onOpenCrumb(index)}>
                <span className="truncate">{name(step)}</span>
              </button>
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

/**
 * What the record workflows are doing, while a scan or a media details run is
 * queued, running, or just ended. It opens that run on Workflows for an
 * account that may see the run; phones show only its icon.
 */
export function RecordScanStatus({ scan, canOpenRun }: { scan: RecordScanState; canOpenRun: boolean }) {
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
          className={`touch-target flex min-h-[var(--control-icon-size)] min-w-[var(--control-icon-size)] items-center justify-center gap-1.5 rounded-md px-1.5 text-xs transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted max-lg:min-h-10 max-lg:min-w-10 ${tone}`}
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
      className={`flex min-h-[var(--control-icon-size)] items-center gap-1.5 px-1.5 text-xs max-lg:min-h-10 max-lg:min-w-10 max-lg:justify-center ${tone}`}
    >
      {content}
    </p>
  );
}

/**
 * The open folder named in full, wrapping as it needs, with a button that
 * shows its details once its listing has arrived.
 */
function RecordFolderHeading({ name, onInfo }: { name: string; onInfo?: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="flex items-start gap-2">
      <h2 className="min-w-0 flex-1 break-words text-xl font-semibold leading-snug [overflow-wrap:anywhere]">{name}</h2>
      {onInfo && (
        <Button
          variant="ghost"
          size="icon"
          className="-mt-1 h-9 w-9 shrink-0 text-muted-foreground"
          aria-label={t("records.info.for", { name })}
          title={t("records.info.action")}
          onClick={onInfo}
        >
          <Info className="h-4 w-4" />
        </Button>
      )}
    </div>
  );
}

/** Switches between the grid and the list view; it shows and names the view it switches to. */
export function RecordViewButton({
  viewMode,
  quiet = false,
  onChange,
}: {
  viewMode: RecordViewMode;
  /** Draws the button without its frame, as phones do. */
  quiet?: boolean;
  onChange: (viewMode: RecordViewMode) => void;
}) {
  const { t } = useTranslation();
  const other = viewMode === "grid" ? "list" : "grid";
  const label = t(other === "list" ? "collection.listView" : "collection.gridView");
  const Icon = other === "list" ? ListIcon : LayoutGrid;
  return (
    <Button
      variant={quiet ? "quiet" : "toolbar"}
      size="icon"
      className={cn(quiet && "h-10 w-10")}
      aria-label={label}
      title={label}
      onClick={() => onChange(other)}
    >
      <Icon className="h-4 w-4" aria-hidden="true" />
    </Button>
  );
}

/**
 * The header of wide layouts: one row with the breadcrumb on the left and scan
 * status, the view, and Continue watching on the right, and below the root the
 * open folder's heading. Phones name the folder in the app header instead
 * (`RecordPhoneTitle`, `RecordPhoneToolbar`).
 */
export function RecordsToolbar({
  trail,
  continueAssets,
  canOpenRun,
  scan,
  viewMode,
  onViewModeChange,
  onOpenCrumb,
  onOpenContinue,
  onFolderInfo,
}: {
  trail: readonly RecordCrumb[];
  continueAssets: readonly RecordAsset[];
  /** Whether the account may open a workflow run on Workflows. */
  canOpenRun: boolean;
  scan: RecordScanState;
  viewMode: RecordViewMode;
  onViewModeChange: (viewMode: RecordViewMode) => void;
  onOpenCrumb: (index: number) => void;
  onOpenContinue: (video: RecordAsset) => void;
  /** Shows the open folder's details; absent at the root and until the folder's listing arrives. */
  onFolderInfo?: () => void;
}) {
  const { t } = useTranslation();
  const open = trail.length > 0 ? trail[trail.length - 1] : null;
  return (
    <div className="space-y-1">
      <div className="flex items-center gap-2">
        <RecordBreadcrumb trail={trail} onOpenCrumb={onOpenCrumb} />
        <div className="flex shrink-0 items-center gap-2">
          <RecordScanStatus scan={scan} canOpenRun={canOpenRun} />
          <RecordViewButton viewMode={viewMode} onChange={onViewModeChange} />
          <RecordContinuePicker assets={continueAssets} onOpen={onOpenContinue} />
        </div>
      </div>
      {open && <RecordFolderHeading name={open.name || t("records.unknownFolder")} onInfo={onFolderInfo} />}
    </div>
  );
}
