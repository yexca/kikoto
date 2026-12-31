import { AlertTriangle, Archive, HardDrive, Loader2 } from "lucide-react";
import type { ReactNode } from "react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";

import { Checkbox } from "@/components/ui/checkbox";
import { NativeSelect } from "@/components/ui/input";
import type { TreeNode } from "@/features/work-detail/media/mediaTreeModel";
import {
  editionLocalRoots,
  remoteFetchExtensions,
  remoteFetchExtensionSelection,
  selectableFetchTargetRoots,
  setRemoteFetchExtensionIncluded,
  type RemoteFetchReadiness,
} from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import { languageLabel, translationKindLabel } from "@/features/work-detail/workflows/RemoteFetchWorkspaceTrees";
import type {
  RemoteFetchFileDecision,
  RemoteFetchPreparation,
  RemoteWorkSavePlan,
  RemoteWorkSavePlanItem,
} from "@/lib/api";
import { fetchRootConflictText } from "@/lib/remoteFetchPlan";
import { cn } from "@/lib/tailwindClassNames";

/** What both layouts of the Fetch dialog show and can do. */
export type RemoteFetchViewProps = {
  root: TreeNode;
  allPaths: string[];
  planByPath: Map<string, RemoteWorkSavePlanItem>;
  selectedPaths: Set<string>;
  selectedLocalPaths: Set<string>;
  selectedBytes: number | null;
  /** Whether a command holds the selection; planning again never does. */
  disabled: boolean;
  readiness: RemoteFetchReadiness;
  plan: RemoteWorkSavePlan | null;
  preparation: RemoteFetchPreparation | null;
  decisions: Record<string, RemoteFetchFileDecision>;
  message: string;
  activeEditionCode: string;
  selectedEditionCode: string;
  checkingEditionCode: string;
  sourceId: number;
  targetRoot: string;
  /** Why the current selection could not be planned, else null. */
  planError: unknown;
  onRetryPlan: () => void;
  onSave: () => void;
  onChange: (paths: Set<string>) => void;
  onLocalChange: (paths: Set<string>) => void;
  onDecisionChange: (decision: RemoteFetchFileDecision) => void;
  /** Resolves to whether the source has the edition. */
  onSelectEdition: (code: string) => Promise<boolean>;
  onTargetRootChange: (root: string) => void;
};

export function SectionLabel({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cn("text-2xs font-medium uppercase tracking-wide text-muted-foreground", className)}>
      {children}
    </div>
  );
}

/** The editions of the work's family, one of which the Fetch downloads. */
export function RemoteFetchEditionList({
  preparation,
  viewingEditionCode,
  selectedEditionCode,
  checkingEditionCode,
  sourceId,
  disabled,
  onSelect,
}: {
  preparation: RemoteFetchPreparation;
  viewingEditionCode: string;
  selectedEditionCode: string;
  checkingEditionCode: string;
  sourceId?: number;
  disabled: boolean;
  onSelect: (code: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <div role="radiogroup" aria-label={t("remoteFetch.languages")} className="flex flex-col gap-2">
      {preparation.editions.map((edition) => (
        <RemoteFetchEditionOption
          key={edition.primaryCode}
          edition={edition}
          viewingEditionCode={viewingEditionCode}
          selectedEditionCode={selectedEditionCode}
          checkingEditionCode={checkingEditionCode}
          sourceId={sourceId}
          disabled={disabled}
          onSelect={onSelect}
        />
      ))}
    </div>
  );
}

function RemoteFetchEditionOption({
  edition,
  viewingEditionCode,
  selectedEditionCode,
  checkingEditionCode,
  sourceId,
  disabled,
  onSelect,
}: {
  edition: RemoteFetchPreparation["editions"][number];
  viewingEditionCode: string;
  selectedEditionCode: string;
  checkingEditionCode: string;
  sourceId?: number;
  disabled: boolean;
  onSelect: (code: string) => void;
}) {
  const { t } = useTranslation();
  const normalizedCode = edition.primaryCode.toUpperCase();
  const viewing = viewingEditionCode.toUpperCase() === normalizedCode;
  const selected = selectedEditionCode.toUpperCase() === normalizedCode;
  const checking = checkingEditionCode.toUpperCase() === normalizedCode;
  const selectedSourceAvailable =
    !sourceId || edition.sources.some((source) => source.sourceId === sourceId && source.status === "available");
  const available = viewing || selectedSourceAvailable;
  const localRoots = editionLocalRoots(edition).length;
  return (
    <label
      title={edition.title}
      className={cn(
        "group relative flex cursor-pointer items-start gap-2.5 rounded-lg border px-3 py-2 text-left transition-colors focus-within:ring-2 focus-within:ring-ring",
        selected ? "border-primary bg-primary/[0.07]" : "bg-background hover:border-foreground/20 hover:bg-muted/50",
        (disabled || checking) && "cursor-default opacity-70",
      )}
    >
      <input
        type="radio"
        name="remote-fetch-edition"
        className="absolute inset-0 h-full w-full cursor-pointer appearance-none rounded-lg opacity-0 disabled:cursor-default"
        checked={selected}
        disabled={disabled || checking}
        aria-label={t("remoteFetch.selectEdition", { code: edition.primaryCode })}
        onChange={() => onSelect(edition.primaryCode)}
      />
      <span
        aria-hidden="true"
        className={cn(
          "mt-0.5 grid h-4 w-4 shrink-0 place-items-center rounded-full border transition-colors",
          selected ? "border-primary" : "border-input bg-background",
        )}
      >
        {selected && <span className="h-2 w-2 rounded-full bg-primary" />}
      </span>
      <span className="min-w-0 flex-1 leading-tight">
        <span className="block truncate text-sm font-medium">
          {languageLabel(edition.metadataLanguage || edition.editionLabel, t)}
        </span>
        <span className="mt-1 flex items-center gap-1.5 whitespace-nowrap text-2xs text-muted-foreground">
          <span className="font-mono">{edition.primaryCode}</span>
          <span aria-hidden="true">·</span>
          <span>{translationKindLabel(edition.translationKind, t)}</span>
        </span>
        <span className="mt-1.5 flex items-center gap-2 whitespace-nowrap text-2xs text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            {checking ? (
              <Loader2 className="h-3 w-3 animate-spin" />
            ) : (
              <span
                aria-hidden="true"
                className={cn("h-1.5 w-1.5 rounded-full", available ? "bg-success" : "bg-muted-foreground/40")}
              />
            )}
            {checking
              ? t("remoteFetch.checking")
              : available
                ? t("remoteFetch.available")
                : t("remoteFetch.notChecked")}
          </span>
          {localRoots > 0 && (
            <span
              className="inline-flex items-center gap-1 rounded-full border border-warning-border bg-warning-surface px-1.5 py-px font-medium text-warning-foreground"
              title={t("remoteFetch.localCount", { count: localRoots })}
            >
              <HardDrive className="h-3 w-3" aria-hidden="true" />
              {t("remoteFetch.inLibrary")}
            </span>
          )}
        </span>
      </span>
    </label>
  );
}

/** One toggle per file type present, which selects or clears every file of that type. */
export function RemoteFetchExtensionToggles({
  allPaths,
  selectedPaths,
  disabled,
  className,
  onChange,
}: {
  allPaths: string[];
  selectedPaths: Set<string>;
  disabled: boolean;
  className?: string;
  onChange: (paths: Set<string>) => void;
}) {
  const { t } = useTranslation();
  const extensions = useMemo(() => remoteFetchExtensions(allPaths), [allPaths]);
  if (extensions.length === 0) return null;
  return (
    <div role="group" aria-label={t("remoteFetch.fileTypes")} className={cn("flex items-center gap-1.5", className)}>
      {extensions.map(({ extension }) => {
        const selection = remoteFetchExtensionSelection(allPaths, selectedPaths, extension);
        const active = selection.checked || selection.indeterminate;
        return (
          <label
            key={extension}
            className={cn(
              "inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-full border pl-1.5 pr-2.5 text-xs transition-colors",
              active ? "border-primary/40 bg-primary/[0.07]" : "bg-background text-muted-foreground hover:bg-muted",
            )}
          >
            <Checkbox
              className="h-4 w-4 rounded-full"
              checked={selection.checked}
              indeterminate={selection.indeterminate}
              disabled={disabled}
              onCheckedChange={() =>
                onChange(setRemoteFetchExtensionIncluded(allPaths, selectedPaths, extension, !selection.checked))
              }
              aria-label={t("remoteFetch.include", { extension: extension.toUpperCase() })}
            />
            <span className="font-medium">{extension.toUpperCase()}</span>
            <span className="tabular-nums text-muted-foreground">{selection.count}</span>
          </label>
        );
      })}
    </div>
  );
}

/** The folder the Fetch publishes into, among the active folders of the edition and the planned one. */
export function RemoteFetchTargetSelect({
  plan,
  preparation,
  activeEditionCode,
  targetRoot,
  disabled,
  fieldSize = "sm",
  onTargetRootChange,
}: {
  plan: RemoteWorkSavePlan;
  preparation?: RemoteFetchPreparation | null;
  activeEditionCode: string;
  targetRoot: string;
  disabled: boolean;
  fieldSize?: "sm" | "lg";
  onTargetRootChange?: (root: string) => void;
}) {
  const { t } = useTranslation();
  const editionCode = (activeEditionCode || plan.primaryCode).toUpperCase();
  const activeEdition = preparation?.editions.find((edition) => edition.primaryCode.toUpperCase() === editionCode);
  const plannedRoot = editionLocalRoots(activeEdition).find((candidate) => candidate.rootPath === plan.saveRoot);
  return (
    <label className="block space-y-1 text-xs text-muted-foreground">
      <span>{t("remoteFetch.publishTarget")}</span>
      <NativeSelect
        fieldSize={fieldSize}
        className={cn("w-full font-mono", fieldSize === "sm" && "h-8 px-2 text-xs")}
        value={targetRoot || plan.saveRoot}
        disabled={disabled || !onTargetRootChange}
        onChange={(event) => onTargetRootChange?.(event.target.value)}
      >
        <option value={plan.saveRoot}>
          {plannedRoot?.role === "external" ? t("remoteFetch.existing") : t("remoteFetch.managed")} · {plan.saveRoot}
        </option>
        {selectableFetchTargetRoots(activeEdition, plan.saveRoot).map((candidate) => (
          <option key={candidate.id} value={candidate.rootPath}>
            {candidate.role === "managed_fetch" ? t("remoteFetch.managed") : t("remoteFetch.existing")} ·{" "}
            {candidate.rootPath}
          </option>
        ))}
      </NativeSelect>
    </label>
  );
}

export function RemoteFetchArchiveRoots({ plan }: { plan?: RemoteWorkSavePlan | null }) {
  const { t } = useTranslation();
  const roots = plan?.archiveRoots ?? [];
  if (roots.length === 0) return null;
  return (
    <section aria-label={t("remoteFetch.archivedAfterFetch")} className="space-y-1 text-xs text-muted-foreground">
      <div className="flex items-center gap-1.5">
        <Archive className="h-3.5 w-3.5 shrink-0" />
        <span>{t("remoteFetch.archivedAfterFetch")}</span>
      </div>
      <ul className="space-y-0.5">
        {roots.map((root) => (
          <li key={root} className="break-all font-mono text-foreground">
            {root}
          </li>
        ))}
      </ul>
    </section>
  );
}

export function RemoteFetchRootConflictAlert({ plan }: { plan?: RemoteWorkSavePlan | null }) {
  const { t } = useTranslation();
  if (!plan?.fetchRoot.conflict) return null;
  return (
    <div
      role="alert"
      className="flex gap-2 rounded-md border border-warning-border bg-warning-surface px-2.5 py-2 text-xs text-warning-foreground"
    >
      <AlertTriangle className="mt-px h-3.5 w-3.5 shrink-0 text-warning" />
      <div className="min-w-0">
        <div className="font-medium">{t("remoteFetch.fetchFolderReview")}</div>
        {plan.fetchRoot.rootPath && <div className="mt-0.5 break-all font-mono">{plan.fetchRoot.rootPath}</div>}
        <div className="mt-1 text-warning-foreground/80">{fetchRootConflictText(plan.fetchRoot)}</div>
      </div>
    </div>
  );
}
