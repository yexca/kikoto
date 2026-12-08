import { ChevronDown, ChevronRight, File, Folder, Trash2 } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Dialog, DialogFooter, DialogHeader } from "@/components/ui/dialog";

import { buildDeleteReviewTree, type DeleteReviewItem, type DeleteReviewTreeNode } from "./deleteReviewTree";

export type { DeleteReviewItem } from "./deleteReviewTree";

/**
 * The two-step review before files are deleted: the first step lists what is
 * removed and what stays, the second asks once more before the destructive
 * action. Every deleted path is listed, as a tree beside what the deletion
 * removes and keeps. The caller words each step; this dialog lays them out the
 * same everywhere.
 */
export function DeleteReviewDialog({
  step,
  reviewTitle,
  reviewDescription,
  confirmDescription,
  summary,
  items,
  removed,
  kept,
  notice,
  confirmLabel,
  deleting,
  onCancel,
  onContinue,
  onConfirm,
}: {
  step: 1 | 2;
  reviewTitle: string;
  reviewDescription: string;
  confirmDescription: string;
  /** The line above the list, such as how many files go. */
  summary: ReactNode;
  items: readonly DeleteReviewItem[];
  removed: readonly string[];
  kept: readonly string[];
  /** A warning under the lists, when the deletion may not go as far as asked. */
  notice?: ReactNode;
  confirmLabel: string;
  deleting: boolean;
  onCancel: () => void;
  onContinue: () => void;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  const tree = useMemo(() => buildDeleteReviewTree(items), [items]);
  return (
    <Dialog onClose={onCancel} layer="overlay-nested" size="2xl" dismissible={!deleting}>
      <DialogHeader
        title={step === 1 ? reviewTitle : t("workflowPage.finalConfirmation")}
        description={step === 1 ? reviewDescription : confirmDescription}
        onClose={onCancel}
        closeLabel={t("content.close")}
      />
      <div className="app-scrollbar flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain text-sm md:grid md:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] md:grid-rows-[minmax(0,1fr)] md:overflow-hidden">
        <div className="flex shrink-0 flex-col border-b md:min-h-0 md:border-b-0 md:border-r">
          <div className="mx-4 mt-4 shrink-0 rounded-md border border-error-border bg-error-surface px-3 py-2 text-error-foreground">
            {summary}
          </div>
          <ul
            aria-label={t("libraryDetail.willBeDeleted")}
            className="app-scrollbar max-h-72 overflow-auto overscroll-contain px-2 py-2 md:max-h-none md:min-h-0 md:flex-1"
          >
            {tree.map((node) => (
              <DeleteReviewTreeRow key={node.path} node={node} inherited={null} />
            ))}
          </ul>
        </div>
        <div className="space-y-3 px-5 py-4 app-scrollbar md:min-h-0 md:overflow-y-auto md:overscroll-contain">
          <section className="rounded-md border border-error-border bg-error-surface p-3">
            <h4 className="font-semibold text-error-foreground">{t("libraryDetail.willBeDeleted")}</h4>
            <ul className="mt-2 list-disc space-y-1 pl-4 text-xs text-muted-foreground">
              {removed.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </section>
          <section className="rounded-md border bg-muted/30 p-3">
            <h4 className="font-semibold">{t("libraryDetail.willBeKept")}</h4>
            <ul className="mt-2 list-disc space-y-1 pl-4 text-xs text-muted-foreground">
              {kept.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          </section>
          {notice && (
            <p className="rounded-md border border-warning-border bg-warning-surface px-3 py-2 text-xs text-warning-foreground">
              {notice}
            </p>
          )}
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onCancel} disabled={deleting}>
          {t("content.cancel")}
        </Button>
        {step === 1 ? (
          <Button onClick={onContinue} disabled={items.length === 0}>
            {t("libraryDetail.continue")}
          </Button>
        ) : (
          <Button variant="destructive" onClick={onConfirm} disabled={deleting || items.length === 0}>
            <Trash2 className="h-4 w-4" />
            {deleting ? t("sources.refreshing") : confirmLabel}
          </Button>
        )}
      </DialogFooter>
    </Dialog>
  );
}

function LabelBadge({ label }: { label: string }) {
  return (
    <span className="shrink-0 rounded border bg-background px-1.5 py-px text-[11px] font-medium leading-4 text-muted-foreground">
      {label}
    </span>
  );
}

/**
 * One deleted path, or a folder of them. A label that the folder above gives
 * for everything in it is not repeated.
 */
function DeleteReviewTreeRow({ node, inherited }: { node: DeleteReviewTreeNode; inherited: string | null }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);
  const labels = node.labels.filter((label) => label !== inherited);
  const contentLabel = node.contentLabel !== inherited ? node.contentLabel : null;
  const expandable = node.children.length > 0;
  const Icon = node.folder ? Folder : File;
  return (
    <li>
      <div className="flex min-h-7 items-center gap-1.5 rounded px-1 text-xs" title={node.path}>
        {expandable ? (
          <button
            type="button"
            className="shrink-0 rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            onClick={() => setOpen((value) => !value)}
            aria-expanded={open}
            aria-label={t(open ? "libraryDetail.collapseFolder" : "libraryDetail.expandFolder", { name: node.name })}
          >
            {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
          </button>
        ) : (
          <span className="w-[1.125rem] shrink-0" aria-hidden="true" />
        )}
        <Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className={`min-w-0 flex-1 truncate ${node.folder ? "font-medium" : ""}`}>{node.name}</span>
        {labels.map((label) => (
          <LabelBadge key={label} label={label} />
        ))}
        {contentLabel && <LabelBadge label={contentLabel} />}
        {node.count > 0 && <span className="shrink-0 tabular-nums text-muted-foreground">{node.count}</span>}
      </div>
      {expandable && open && (
        <ul className="ml-3 border-l pl-1.5">
          {node.children.map((child) => (
            <DeleteReviewTreeRow key={child.path} node={child} inherited={node.contentLabel ?? inherited} />
          ))}
        </ul>
      )}
    </li>
  );
}
