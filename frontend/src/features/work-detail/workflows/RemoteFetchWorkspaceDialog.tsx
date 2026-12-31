import { HardDriveDownload, X } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { remoteSelectablePaths } from "@/features/work-detail/media/mediaTreeModel";
import { RemoteFetchCompactView, type RemoteFetchSheet } from "@/features/work-detail/workflows/RemoteFetchCompactView";
import type { RemoteFetchViewProps } from "@/features/work-detail/workflows/RemoteFetchParts";
import { RemoteFetchWideView } from "@/features/work-detail/workflows/RemoteFetchWideView";
import {
  remoteDetailActionCode,
  remoteFetchSelectedBytes,
  type RemoteFetchDraft,
} from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import { remoteFetchCurrentEditionCode } from "@/features/work-detail/workflows/RemoteFetchWorkspaceTrees";
import type { RemoteFetchWorkspace } from "@/features/work-detail/workflows/useRemoteFetchWorkspace";
import { useMediaQuery } from "@/hooks/useMediaQuery";

export function RemoteFetchWorkspaceDialog({ workspace }: { workspace: RemoteFetchWorkspace }) {
  if (!workspace.draft) return null;
  return <RemoteFetchDialog workspace={workspace} draft={workspace.draft} />;
}

function RemoteFetchDialog({ workspace, draft }: { workspace: RemoteFetchWorkspace; draft: RemoteFetchDraft }) {
  const { t } = useTranslation();
  const wide = useMediaQuery("(min-width: 1024px)");
  const [sheet, setSheet] = useState<RemoteFetchSheet | null>(null);
  const [checkingEditionCode, setCheckingEditionCode] = useState("");
  const { tree, isBusy } = workspace;
  const { plan } = draft;
  const workCode = remoteDetailActionCode(draft.detail);
  const activeEditionCode = draft.intent.editionCode || plan?.editionCode || plan?.primaryCode || workCode;
  const view: RemoteFetchViewProps = {
    root: tree,
    allPaths: useMemo(() => remoteSelectablePaths(tree), [tree]),
    planByPath: useMemo(() => new Map((plan?.items ?? []).map((item) => [item.path, item])), [plan]),
    selectedPaths: draft.selectedPaths,
    selectedLocalPaths: draft.selectedLocalPaths,
    selectedBytes: useMemo(() => remoteFetchSelectedBytes(tree, draft.selectedPaths), [tree, draft.selectedPaths]),
    disabled: isBusy,
    readiness: workspace.readiness,
    plan,
    preparation: draft.preparation ?? plan?.preparation ?? null,
    decisions: draft.decisions,
    message: draft.message,
    activeEditionCode,
    selectedEditionCode: remoteFetchCurrentEditionCode(plan, activeEditionCode),
    checkingEditionCode,
    sourceId: draft.intent.sourceId,
    targetRoot: draft.targetRoot,
    planError: workspace.planError,
    onRetryPlan: workspace.retryPlan,
    onSave: () => void workspace.save(),
    onChange: workspace.setSelectedPaths,
    onLocalChange: workspace.setSelectedLocalPaths,
    onDecisionChange: workspace.setDecision,
    onSelectEdition: (code) => {
      setCheckingEditionCode(code);
      return workspace.selectEdition(code).finally(() => setCheckingEditionCode(""));
    },
    onTargetRootChange: workspace.setTargetRoot,
  };
  return (
    <Dialog
      onClose={workspace.close}
      size="full"
      dismissible={!isBusy}
      closeOnEscape={wide || sheet === null}
      ariaLabel={t("remoteFetch.title")}
      marker="remote-fetch"
      className="h-[var(--dialog-max-height)] max-w-7xl bg-background md:h-[min(90dvh,var(--dialog-max-height))]"
    >
      <RemoteFetchDialogHeader
        readOnly={workspace.readOnly}
        disabled={isBusy}
        workCode={plan?.primaryCode || workCode}
        workTitle={draft.detail.title}
        sourceName={draft.intent.sourceDisplayName || draft.detail.sourceName}
        onClose={workspace.close}
      />
      {wide ? (
        <RemoteFetchWideView {...view} onClose={workspace.close} />
      ) : (
        <RemoteFetchCompactView {...view} sheet={sheet} onSheetChange={setSheet} />
      )}
    </Dialog>
  );
}

function RemoteFetchDialogHeader({
  readOnly,
  disabled,
  workCode,
  workTitle,
  sourceName,
  onClose,
}: {
  readOnly: boolean;
  disabled: boolean;
  workCode: string;
  workTitle: string;
  sourceName: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex shrink-0 items-start gap-3 border-b px-4 py-3 sm:px-5">
      <div className="mt-0.5 hidden h-9 w-9 shrink-0 place-items-center rounded-full bg-primary/10 text-primary sm:grid">
        <HardDriveDownload className="h-4 w-4" />
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <h3 className="text-base font-semibold leading-6">{t("remoteFetch.title")}</h3>
          {readOnly && <Badge variant="outline">{t("remoteFetch.demoPreview")}</Badge>}
        </div>
        <div className="mt-0.5 flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
          {workCode && (
            <span className="shrink-0 rounded border bg-muted/60 px-1.5 py-px font-mono text-2xs text-foreground">
              {workCode}
            </span>
          )}
          {workTitle && (
            <span className="min-w-0 truncate" title={workTitle}>
              {workTitle}
            </span>
          )}
          {sourceName && (
            <span className="hidden shrink-0 sm:inline">· {t("remoteFetch.fromSource", { source: sourceName })}</span>
          )}
        </div>
      </div>
      <Button
        variant="ghost"
        size="icon"
        className="-mr-1.5 shrink-0"
        title={t("remoteFetch.close")}
        aria-label={t("remoteFetch.close")}
        onClick={onClose}
        disabled={disabled}
      >
        <X className="h-4 w-4" />
      </Button>
    </div>
  );
}
