import { ChevronDown, ChevronRight, File, Folder } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Dialog, DialogBody, DialogHeader } from "@/components/ui/dialog";
import { useMediaQuery } from "@/hooks/useMediaQuery";
import { cn } from "@/lib/tailwindClassNames";

import { DeleteAcknowledgeFooter } from "./DeleteAcknowledgeFooter";
import { buildDeleteReviewTree, type DeleteReviewItem, type DeleteReviewTreeNode } from "./deleteReviewTree";

export type { DeleteReviewItem } from "./deleteReviewTree";

/** From here on the deleted files stand beside what the deletion keeps, the choice, and the actions. */
const columnsQuery = "(min-width: 768px)";

/**
 * Asks before files are deleted, in one step: what goes, a choice when the
 * caller offers one, and a checkbox that turns on the destructive action.
 * Every deleted path is listed: on the left of a wide window, and in one column
 * with the rest on a phone. The caller words the dialog; it lays it out the
 * same everywhere.
 */
export function DeleteReviewDialog({
  title,
  description,
  items,
  folder,
  children,
  acknowledgement,
  scope,
  confirmLabel,
  deleting,
  onCancel,
  onConfirm,
}: {
  title: string;
  /** What stays, or where the files go. */
  description?: string;
  items: readonly DeleteReviewItem[];
  /** The folder that goes as a whole: it heads its files, which fold behind it on a phone. */
  folder?: { name: string; detail: string };
  /** A choice about the deletion. */
  children?: ReactNode;
  acknowledgement?: string;
  scope?: string;
  confirmLabel: string;
  deleting: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  const tree = useMemo(() => buildDeleteReviewTree(items), [items]);
  // Without a folder to open there is no toggle to line the files up with.
  const flat = tree.every((node) => node.children.length === 0);
  const columns = useMediaQuery(columnsQuery);
  const [open, setOpen] = useState(!folder);
  const folderName = folder && (
    <>
      <Folder className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="min-w-0 flex-1">
        <span className="block break-words font-mono text-xs [overflow-wrap:anywhere]">{folder.name}</span>
        <span className="block text-xs tabular-nums text-muted-foreground">{folder.detail}</span>
      </span>
    </>
  );
  const list = (className: string) => (
    <ul
      aria-label={t("libraryDetail.willBeDeleted")}
      className={cn("app-scrollbar overflow-auto overscroll-contain px-2 py-2", className)}
    >
      {tree.map((node) => (
        <DeleteReviewTreeRow key={node.path} node={node} inherited={null} flat={flat} />
      ))}
    </ul>
  );
  const footer = (
    <DeleteAcknowledgeFooter
      acknowledgement={acknowledgement}
      scope={scope}
      confirmLabel={confirmLabel}
      ready={items.length > 0}
      deleting={deleting}
      onCancel={onCancel}
      onConfirm={onConfirm}
    />
  );
  return (
    <Dialog onClose={onCancel} layer="overlay-nested" size={columns ? "2xl" : "lg"} dismissible={!deleting}>
      <DialogHeader
        title={title}
        description={columns ? undefined : description}
        onClose={onCancel}
        closeLabel={t("content.close")}
      />
      {columns ? (
        <div className="grid max-h-[30rem] min-h-0 flex-1 grid-cols-[minmax(0,3fr)_minmax(20rem,2fr)] grid-rows-[minmax(0,1fr)] overflow-hidden text-sm">
          <div className="flex min-h-0 flex-col border-r">
            {folder && <div className="flex shrink-0 items-center gap-2 border-b px-4 py-2.5">{folderName}</div>}
            {list("min-h-0 flex-1")}
          </div>
          <div className="flex min-h-0 flex-col">
            <div className="app-scrollbar min-h-0 flex-1 space-y-3 overflow-y-auto overscroll-contain px-5 py-4">
              {description && <p className="leading-6 text-muted-foreground">{description}</p>}
              {children}
            </div>
            {footer}
          </div>
        </div>
      ) : (
        <>
          <DialogBody className="space-y-4 text-sm">
            <div className="overflow-hidden rounded-md border">
              {folder && (
                <button
                  type="button"
                  className="flex min-h-11 w-full items-center gap-2 px-3 py-2 text-left hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                  aria-expanded={open}
                  onClick={() => setOpen((value) => !value)}
                >
                  {folderName}
                  <ChevronDown
                    className={cn("h-4 w-4 shrink-0 text-muted-foreground transition-transform", open && "rotate-180")}
                    aria-hidden="true"
                  />
                </button>
              )}
              {open && list(cn("max-h-64", folder && "border-t"))}
            </div>
            {children}
          </DialogBody>
          {footer}
        </>
      )}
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
function DeleteReviewTreeRow({
  node,
  inherited,
  flat = false,
}: {
  node: DeleteReviewTreeNode;
  inherited: string | null;
  flat?: boolean;
}) {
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
          !flat && <span className="w-[1.125rem] shrink-0" aria-hidden="true" />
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
