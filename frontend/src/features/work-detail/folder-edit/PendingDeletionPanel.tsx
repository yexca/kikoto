import type { TFunction } from "i18next";
import { FolderMinus, Undo2 } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import type { PendingDeletion, PendingDeletions } from "@/features/work-detail/folder-edit/fileWorkspaceModel";
import { KindIcon, PaneNote } from "@/features/work-detail/folder-edit/FolderEditPanes";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import { cn } from "@/lib/tailwindClassNames";

/**
 * Everything the edit deletes when it is applied, by folder, with a way to
 * keep each item. It is a draft of the edit, not a place deleted files go to:
 * once the edit runs, nothing listed here can be restored.
 */
export function PendingDeletionPanel({
  pending,
  disabled,
  onKeep,
  header,
  className,
}: {
  pending: PendingDeletions;
  disabled: boolean;
  onKeep: (item: PendingDeletion) => void;
  /** Replaces the panel's own head, such as a wide pane's. */
  header?: ReactNode;
  className?: string;
}) {
  const { t } = useTranslation();
  return (
    <section
      aria-label={t("fileWorkspace.pending.title")}
      className={cn("flex min-h-0 flex-1 flex-col bg-card", className)}
    >
      {/* The view's own tab names it, so its head only sums it up. */}
      {header ??
        (pending.groups.length > 0 && (
          <div className="flex shrink-0 items-center justify-between gap-3 border-b px-3 py-2.5 lg:px-4">
            <p className="min-w-0 text-xs text-muted-foreground">{t("fileWorkspace.pending.hint")}</p>
            {pending.files > 0 && <PendingTotal pending={pending} />}
          </div>
        ))}
      <div className="app-scroll min-h-0 flex-1 overflow-auto overscroll-contain px-2 py-2">
        {pending.groups.length === 0 ? (
          <PaneNote>{t("fileWorkspace.pending.empty")}</PaneNote>
        ) : (
          <div className="space-y-3">
            {header && <p className="px-2 pt-1 text-xs text-muted-foreground">{t("fileWorkspace.pending.hint")}</p>}
            {pending.groups.map((group) => (
              <div key={group.key} role="group" aria-label={groupLabel(group, t)}>
                <div className="flex items-center gap-1.5 px-2 pb-1 text-2xs font-medium uppercase tracking-wide text-muted-foreground">
                  <span className="truncate">{groupLabel(group, t)}</span>
                </div>
                <ul className="space-y-px">
                  {group.items.map((item) => (
                    <PendingRow key={item.key} item={item} disabled={disabled} onKeep={() => onKeep(item)} />
                  ))}
                </ul>
              </div>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}

/** How many files the edit deletes and how much room that frees. */
export function PendingTotal({ pending }: { pending: PendingDeletions }) {
  const { t } = useTranslation();
  return (
    <span className="shrink-0 rounded-full bg-error-surface px-1.5 py-px text-xs font-medium tabular-nums text-error-foreground">
      {t("fileWorkspace.pending.total", { count: pending.files, size: formatBytes(pending.sizeBytes) })}
    </span>
  );
}

function groupLabel(group: PendingDeletions["groups"][number], t: TFunction) {
  if (group.merged) return t("fileWorkspace.pending.mergedFolders");
  return group.folder ? t("fileWorkspace.pending.inFolder", { folder: group.folder }) : t("folderEdit.rootFolder");
}

function PendingRow({ item, disabled, onKeep }: { item: PendingDeletion; disabled: boolean; onKeep: () => void }) {
  const { t } = useTranslation();
  const name = item.kind === "merged" ? item.resource.rootPath : item.name;
  const detail =
    item.kind === "merged"
      ? [
          t("fileWorkspace.pending.mergedDetail"),
          item.files === null
            ? t("fileWorkspace.pending.mergedLoading")
            : t("folderEdit.mergeFolderFiles", { count: item.files }),
          item.files ? formatBytes(item.sizeBytes) : "",
        ]
      : [
          item.kind === "replaced" ? t("fileWorkspace.pending.replaced") : "",
          item.sizeBytes === null ? "" : formatBytes(item.sizeBytes),
        ];
  return (
    <li className="flex min-h-11 items-center gap-2 rounded-md px-2 py-1 text-sm hover:bg-muted/60">
      {item.kind === "merged" ? (
        <FolderMinus className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      ) : (
        <KindIcon kind={item.fileKind} />
      )}
      <div className="min-w-0 flex-1" title={item.kind === "merged" ? item.resource.rootPath : item.path}>
        <div className="truncate">{name}</div>
        <div className="truncate text-2xs tabular-nums text-muted-foreground">{detail.filter(Boolean).join(" · ")}</div>
      </div>
      <Button
        variant="ghost"
        size="sm"
        className="shrink-0 gap-1 px-2"
        disabled={disabled}
        aria-label={t(item.kind === "merged" ? "fileWorkspace.pending.keepFolder" : "fileWorkspace.pending.keepFile", {
          name,
        })}
        onClick={onKeep}
      >
        <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
        {t("fileWorkspace.pending.keep")}
      </Button>
    </li>
  );
}
