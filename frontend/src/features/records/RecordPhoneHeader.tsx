import { Check, ChevronLeft, Clapperboard, Folder, Info, type LucideIcon } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { PhoneTitleMenuButton, phoneTitleMenuClassName } from "@/components/collection/PhoneTitleMenuButton";
import { PageHeaderActions, PageHeaderTitle } from "@/components/pageHeader";
import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Button } from "@/components/ui/button";
import { usePageAtTop } from "@/hooks/usePageAtTop";
import type { RecordAsset } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import { RecordContinuePicker } from "./RecordContinuePicker";
import type { RecordCrumb } from "./recordsLocation";
import { RecordScanStatus, RecordViewButton } from "./RecordsToolbar";
import type { RecordViewMode } from "./recordViewMode";
import type { RecordScanState } from "./useRecordScan";

const pathItemClassName =
  "flex min-h-11 w-full items-center gap-2.5 rounded-md px-3 py-1.5 text-left transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-none";

/**
 * The open folder's name as the phone page's title. It opens the path to the
 * folder, from the root down, where each step opens its folder and every name
 * shows in full, followed by the folder's details.
 */
function RecordPathMenu({
  trail,
  onOpenCrumb,
  onInfo,
}: {
  trail: readonly RecordCrumb[];
  onOpenCrumb: (index: number) => void;
  onInfo?: () => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const anchorRef = useRef<HTMLDivElement | null>(null);
  const nameOf = (step: RecordCrumb) => step.name || t("records.unknownFolder");
  const current = trail.length - 1;
  const choose = (action: () => void) => {
    setOpen(false);
    action();
  };
  const steps: { name: string; icon: LucideIcon; index: number }[] = [
    { name: t("nav.record"), icon: Clapperboard, index: -1 },
    ...trail.map((step, index) => ({ name: nameOf(step), icon: Folder, index })),
  ];
  return (
    <div className={phoneTitleMenuClassName("header")} ref={anchorRef}>
      <PhoneTitleMenuButton
        placement="header"
        open={open}
        aria-label={t("records.pathMenu", { name: nameOf(trail[current]) })}
        onClick={() => setOpen((value) => !value)}
      >
        {nameOf(trail[current])}
      </PhoneTitleMenuButton>
      <AnchoredPopover
        open={open}
        anchorRef={anchorRef}
        onOpenChange={setOpen}
        bottomCollisionPadding={168}
        className="w-max min-w-48 max-w-[min(20rem,calc(100vw-1.5rem))] p-1 text-sm"
      >
        <div role="menu" aria-label={t("records.breadcrumb")}>
          {steps.map(({ name, icon: Icon, index }) => {
            const isCurrent = index === current;
            return (
              <button
                key={index}
                type="button"
                role="menuitem"
                aria-current={isCurrent ? "page" : undefined}
                className={cn(pathItemClassName, isCurrent && "bg-primary/10 font-medium text-primary")}
                onClick={() => choose(() => !isCurrent && onOpenCrumb(index))}
              >
                <Icon className={cn("h-4 w-4 shrink-0", !isCurrent && "text-muted-foreground")} aria-hidden="true" />
                <span className="min-w-0 flex-1 break-words [overflow-wrap:anywhere]">{name}</span>
                {isCurrent && <Check className="h-4 w-4 shrink-0" aria-hidden="true" />}
              </button>
            );
          })}
          {onInfo && (
            <>
              <div role="separator" className="mx-2 my-1 h-px bg-border" />
              <button type="button" role="menuitem" className={pathItemClassName} onClick={() => choose(onInfo)}>
                <Info className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                {t("records.info.action")}
              </button>
            </>
          )}
        </div>
      </AnchoredPopover>
    </div>
  );
}

/**
 * The phone page's title in the app header: the page's own name at the root,
 * and the open folder's name with its path menu below it. It stays while the
 * page scrolls, so the open folder is always named and its path within reach.
 */
export function RecordPhoneTitle({
  trail,
  onOpenCrumb,
  onFolderInfo,
}: {
  trail: readonly RecordCrumb[];
  /** The index of the trail step to open; -1 opens the root. */
  onOpenCrumb: (index: number) => void;
  /** Shows the open folder's details; absent at the root and until the folder's listing arrives. */
  onFolderInfo?: () => void;
}) {
  const atTop = usePageAtTop();
  const inFolder = trail.length > 0;
  return (
    <PageHeaderTitle replacesTitle={inFolder} flush={atTop}>
      {inFolder && <RecordPathMenu trail={trail} onOpenCrumb={onOpenCrumb} onInfo={onFolderInfo} />}
    </PageHeaderTitle>
  );
}

/**
 * The phone controls. In a folder they are one frameless row: the step up to
 * the parent folder, then scan status, Continue watching, and the view. The
 * root has no parent and lists Continue watching on the page itself, so its
 * view button and scan status sit in the app header and it draws no row.
 */
export function RecordPhoneToolbar({
  atRoot,
  trail,
  continueAssets,
  canOpenRun,
  scan,
  viewMode,
  joinsHeader,
  onViewModeChange,
  onOpenCrumb,
  onOpenContinue,
}: {
  atRoot: boolean;
  /** Empty in a folder opened from a link until its listing names the path; the step up then leads to the root. */
  trail: readonly RecordCrumb[];
  continueAssets: readonly RecordAsset[];
  /** Whether the account may open a workflow run on Workflows. */
  canOpenRun: boolean;
  scan: RecordScanState;
  viewMode: RecordViewMode;
  /** Set when nothing sits between the header and this row. */
  joinsHeader: boolean;
  onViewModeChange: (viewMode: RecordViewMode) => void;
  onOpenCrumb: (index: number) => void;
  onOpenContinue: (asset: RecordAsset) => void;
}) {
  const { t } = useTranslation();
  const status = <RecordScanStatus scan={scan} canOpenRun={canOpenRun} />;
  const view = <RecordViewButton quiet viewMode={viewMode} onChange={onViewModeChange} />;
  if (atRoot) {
    return (
      <PageHeaderActions>
        {status}
        {view}
      </PageHeaderActions>
    );
  }
  const parentIndex = Math.max(trail.length - 2, -1);
  const parent = parentIndex < 0 ? t("nav.record") : trail[parentIndex].name || t("records.unknownFolder");
  return (
    <div
      className={cn(
        "mb-1 flex min-h-10 min-w-0 items-center justify-between gap-2",
        joinsHeader && "-mt-[var(--page-padding-y)]",
      )}
      data-toast-avoid
    >
      {/* The step's icon and the last button's icon line up with the items' edges. */}
      <nav aria-label={t("records.breadcrumb")} className="-ml-2 flex min-w-0 flex-1">
        <Button
          variant="quiet"
          size="sm"
          className="h-10 min-w-0 gap-1 px-2 text-sm"
          aria-label={t("records.openParent", { name: parent })}
          title={parent}
          onClick={() => onOpenCrumb(parentIndex)}
        >
          <ChevronLeft className="h-4 w-4 shrink-0" aria-hidden="true" />
          <span className="min-w-0 truncate">{parent}</span>
        </Button>
      </nav>
      <div className="-mr-3 flex shrink-0 items-center">
        {status}
        <RecordContinuePicker quiet phone assets={continueAssets} onOpen={onOpenContinue} />
        {view}
      </div>
    </div>
  );
}
