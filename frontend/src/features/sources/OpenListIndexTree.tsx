import { ChevronRight, Folder, Loader2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { cn } from "@/lib/tailwindClassNames";

import {
  openListIndexDirState,
  openListIndexErrorKey,
  type OpenListIndexTreeNode,
  visibleOpenListIndexDirs,
} from "./openListIndexModel";

const stateDotClassNames = {
  listed: "bg-success",
  pending: "bg-muted-foreground/40",
  failed: "bg-error",
  running: "bg-info",
} as const;

/**
 * The index as a folder tree from its root. A folder opens on demand, so only
 * the levels someone looks at are read; each row names its state, its works,
 * and what is left below it. Selecting a row shows the folder's details.
 */
export function OpenListIndexTree({
  rootPath,
  nodes,
  expanded,
  selected,
  problemsOnly,
  onToggle,
  onSelect,
  onReload,
}: {
  rootPath: string;
  nodes: Record<string, OpenListIndexTreeNode>;
  expanded: ReadonlySet<string>;
  selected: string | null;
  problemsOnly: boolean;
  onToggle: (path: string) => void;
  onSelect: (path: string) => void;
  onReload: (path: string) => void;
}) {
  const { t } = useTranslation();
  const root = nodes[rootPath];
  if (!root) return null;
  return (
    <ul className="min-w-0 py-1" aria-label={t("openListIndex.folders")}>
      <OpenListIndexTreeRow
        node={root}
        rootDepth={root.dir.depth}
        nodes={nodes}
        expanded={expanded}
        selected={selected}
        problemsOnly={problemsOnly}
        onToggle={onToggle}
        onSelect={onSelect}
        onReload={onReload}
      />
    </ul>
  );
}

function OpenListIndexTreeRow({
  node,
  rootDepth,
  nodes,
  expanded,
  selected,
  problemsOnly,
  onToggle,
  onSelect,
  onReload,
}: {
  node: OpenListIndexTreeNode;
  rootDepth: number;
  nodes: Record<string, OpenListIndexTreeNode>;
  expanded: ReadonlySet<string>;
  selected: string | null;
  problemsOnly: boolean;
  onToggle: (path: string) => void;
  onSelect: (path: string) => void;
  onReload: (path: string) => void;
}) {
  const { t } = useTranslation();
  const { dir } = node;
  const open = expanded.has(dir.path);
  const isSelected = selected === dir.path;
  const state = openListIndexDirState(dir);
  const children = visibleOpenListIndexDirs(
    (node.children ?? []).flatMap((path) => (nodes[path] ? [nodes[path].dir] : [])),
    problemsOnly,
  );
  const indent = Math.min(dir.depth - rootDepth, 12);
  const left = [
    dir.subtree.pending > 0 ? t("openListIndex.dirsPending", { count: dir.subtree.pending }) : "",
    dir.subtree.failed > 0 ? t("openListIndex.dirsFailed", { count: dir.subtree.failed }) : "",
  ].filter(Boolean);

  return (
    <li className="min-w-0">
      <div
        className={cn(
          "group flex min-w-0 items-center gap-1 rounded-md pr-2 transition-colors hover:bg-muted/60",
          isSelected && "bg-muted",
        )}
        style={{ paddingLeft: `${indent * 1.25}rem` }}
      >
        {dir.expandable ? (
          <button
            type="button"
            className="touch-target relative grid h-7 w-7 shrink-0 place-items-center rounded-md text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            aria-expanded={open}
            aria-label={t(open ? "openListIndex.collapseNamed" : "openListIndex.expandNamed", { name: dir.name })}
            onClick={() => onToggle(dir.path)}
          >
            {node.loading ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <ChevronRight className={cn("h-3.5 w-3.5 transition-transform", open && "rotate-90")} />
            )}
          </button>
        ) : (
          <span className="h-7 w-7 shrink-0" aria-hidden="true" />
        )}
        <button
          type="button"
          className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5 rounded-md py-1.5 text-left text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          aria-pressed={isSelected}
          onClick={() => onSelect(dir.path)}
        >
          <span className="flex min-w-0 flex-1 items-center gap-1.5">
            <span className={cn("h-2 w-2 shrink-0 rounded-full", stateDotClassNames[state])} aria-hidden="true" />
            <Folder className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
            <span className="truncate" title={dir.path}>
              {dir.name}
            </span>
          </span>
          <span className="flex shrink-0 flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
            <span className={cn(state === "failed" && "text-error-foreground")}>
              {state === "failed"
                ? t(`openListIndex.errorKinds.${openListIndexErrorKey(dir.errorKind)}`)
                : t(`openListIndex.dirStatus.${state}`)}
            </span>
            <span>{t("openListIndex.worksCount", { count: dir.subtree.works })}</span>
            {left.length > 0 && (
              <span className={cn(dir.subtree.failed > 0 && "text-warning-foreground")}>
                {left.join(t("openListIndex.listSeparator"))}
              </span>
            )}
          </span>
        </button>
      </div>
      {open && (
        <>
          {node.failed && (
            <div className="py-1" style={{ paddingLeft: `${(indent + 1) * 1.25 + 1.75}rem` }}>
              <FailureNotice
                size="line"
                title={t("openListIndex.foldersLoadFailed")}
                error={node.error}
                onRetry={() => onReload(node.dir.path)}
              />
            </div>
          )}
          {children.length > 0 && (
            <ul className="min-w-0">
              {children.map((child) => (
                <OpenListIndexTreeRow
                  key={child.path}
                  node={nodes[child.path]}
                  rootDepth={rootDepth}
                  nodes={nodes}
                  expanded={expanded}
                  selected={selected}
                  problemsOnly={problemsOnly}
                  onToggle={onToggle}
                  onSelect={onSelect}
                  onReload={onReload}
                />
              ))}
            </ul>
          )}
        </>
      )}
    </li>
  );
}
