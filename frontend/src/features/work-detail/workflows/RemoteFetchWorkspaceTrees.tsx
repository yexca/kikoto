import {
  ChevronDown,
  ChevronRight,
  FileAudio,
  FileText,
  FileVideo,
  Folder,
  HardDrive,
  Image as ImageIcon,
} from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { fileIcon } from "@/features/work-detail/dialogs/mediaFilePresentation";
import { formatBytes, remoteSelectablePaths, type TreeNode } from "@/features/work-detail/media/mediaTreeModel";
import { FetchSelectionFileRow, FetchSelectionFolderRow } from "@/features/work-detail/workflows/RemoteFetchTreeRows";
import { remoteFetchItemDecision } from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import {
  type RemoteFetchFileDecision,
  type RemoteFetchResolution,
  type RemoteWorkSavePlan,
  type RemoteWorkSavePlanItem,
} from "@/lib/api";
import { naturalNameCompare } from "@/lib/naturalNameOrder";
import { targetConflictText } from "@/lib/remoteFetchPlan";

type RemoteFetchDecisions = Record<string, RemoteFetchFileDecision>;

type RemoteFetchResultNode = {
  name: string;
  path: string;
  children: Map<string, RemoteFetchResultNode>;
  items: RemoteWorkSavePlan["items"];
};

export function RemoteFetchResultTree({
  plan,
  decisions,
  onDecisionChange,
}: {
  plan: RemoteWorkSavePlan;
  decisions: RemoteFetchDecisions;
  onDecisionChange?: (decision: RemoteFetchFileDecision) => void;
}) {
  const root = useMemo(() => {
    const result: RemoteFetchResultNode = { name: "", path: "", children: new Map(), items: [] };
    const prefix = `${plan.saveRoot.replace(/\\/g, "/").replace(/\/$/, "")}/`;
    for (const item of plan.items) {
      const normalized = item.targetPath.replace(/\\/g, "/");
      const relative = normalized.startsWith(prefix) ? normalized.slice(prefix.length) : normalized;
      const parts = relative.split("/").filter(Boolean);
      let node = result;
      for (const folder of parts.slice(0, -1)) {
        const path = node.path ? `${node.path}/${folder}` : folder;
        if (!node.children.has(folder))
          node.children.set(folder, { name: folder, path, children: new Map(), items: [] });
        node = node.children.get(folder)!;
      }
      node.items.push({ ...item, path: parts.length > 0 ? parts[parts.length - 1] : item.path });
    }
    return result;
  }, [plan]);
  return (
    <RemoteFetchResultNodeView node={root} depth={0} decisions={decisions} onDecisionChange={onDecisionChange} isRoot />
  );
}

function RemoteFetchResultNodeView({
  node,
  depth,
  decisions,
  onDecisionChange,
  isRoot = false,
}: {
  node: RemoteFetchResultNode;
  depth: number;
  decisions: RemoteFetchDecisions;
  onDecisionChange?: (decision: RemoteFetchFileDecision) => void;
  isRoot?: boolean;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);
  const folders = Array.from(node.children.values()).sort((left, right) => naturalNameCompare(left.name, right.name));
  const items = [...node.items].sort((left, right) => naturalNameCompare(left.path, right.path));
  return (
    <div className="space-y-1">
      {!isRoot && (
        <button
          type="button"
          className="flex min-h-8 w-full items-center gap-2 rounded-md px-2 text-left text-sm hover:bg-muted/70"
          style={{ paddingLeft: depth * 14 + 8 }}
          onClick={() => setOpen((value) => !value)}
        >
          {open ? (
            <ChevronDown className="h-3.5 w-3.5 text-muted-foreground" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />
          )}
          <Folder className="h-4 w-4 text-muted-foreground" />
          <span className="truncate">{node.name}</span>
        </button>
      )}
      {(isRoot || open) &&
        folders.map((child) => (
          <RemoteFetchResultNodeView
            key={child.path}
            node={child}
            depth={depth + 1}
            decisions={decisions}
            onDecisionChange={onDecisionChange}
          />
        ))}
      {(isRoot || open) &&
        items.map((item) => {
          const decision = remoteFetchItemDecision(decisions, item);
          const showEditor = item.targetConflict || decision.resolution !== "auto" || item.sourceOptions.length > 1;
          const updateDecision = (patch: Partial<RemoteFetchFileDecision>) =>
            onDecisionChange?.({ ...decision, ...patch });
          return (
            <div
              key={item.itemKey || item.targetPath}
              className={item.targetConflict ? "rounded-md bg-error-surface/50" : "rounded-md hover:bg-muted/60"}
              style={{ marginLeft: (depth + 1) * 14 }}
              title={item.targetPath}
            >
              <div className="flex min-h-8 items-center gap-2 px-2 text-xs">
                <span className="w-3.5 shrink-0" />
                {kindIcon(item.kind, "h-3.5 w-3.5")}
                <span className="min-w-0 flex-1 truncate">{item.path}</span>
                {item.sizeBytes !== null && (
                  <span className="hidden shrink-0 tabular-nums text-muted-foreground sm:inline">
                    {formatBytes(item.sizeBytes)}
                  </span>
                )}
                <Badge
                  variant={item.targetConflict ? "error" : fetchResultActionVariant(item.action)}
                  className="shrink-0 px-2 py-0 text-2xs"
                >
                  {t(fetchResultActionKey(item.action))}
                </Badge>
              </div>
              {showEditor && (
                <div className="grid gap-2 border-t px-2 py-2 text-xs sm:grid-cols-2">
                  {item.sourceOptions.length > 1 && (
                    <label className="space-y-1">
                      <span className="text-muted-foreground">{t("remoteFetch.remoteSource")}</span>
                      <select
                        className="h-8 w-full rounded-md border bg-background px-2"
                        value={decision.sourceId || item.remoteSourceId}
                        onChange={(event) => updateDecision({ sourceId: Number(event.target.value) })}
                      >
                        {item.sourceOptions.map((option) => (
                          <option key={option.sourceId} value={option.sourceId}>
                            {option.sourceName}
                            {option.path !== item.path ? ` · ${option.path}` : ""}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  {(item.targetConflict || decision.resolution !== "auto") && (
                    <label className="space-y-1">
                      <span className="text-muted-foreground">{t("remoteFetch.conflictAction")}</span>
                      <select
                        className="h-8 w-full rounded-md border bg-background px-2"
                        value={decision.resolution}
                        onChange={(event) =>
                          updateDecision({ resolution: event.target.value as RemoteFetchResolution })
                        }
                      >
                        <option value="auto">{t("remoteFetch.unresolved")}</option>
                        <option value="keep_local">{t("remoteFetch.keepLocal")}</option>
                        <option value="replace">{t("remoteFetch.replaceSelected")}</option>
                        <option value="keep_both">{t("remoteFetch.keepBoth")}</option>
                        <option value="rename">{t("remoteFetch.renameIncoming")}</option>
                        <option value="exclude">{t("remoteFetch.exclude")}</option>
                      </select>
                    </label>
                  )}
                  {decision.resolution === "rename" && (
                    <label className="space-y-1 sm:col-span-2">
                      <span className="text-muted-foreground">{t("remoteFetch.targetPath")}</span>
                      <input
                        className="h-8 w-full rounded-md border bg-background px-2"
                        value={decision.targetPath}
                        onChange={(event) => updateDecision({ targetPath: event.target.value })}
                      />
                    </label>
                  )}
                  {targetConflictText(item) && (
                    <div className="text-error-foreground sm:col-span-2">{targetConflictText(item)}</div>
                  )}
                </div>
              )}
            </div>
          );
        })}
    </div>
  );
}

type RemoteFetchLocalTree = {
  name: string;
  path: string;
  children: Map<string, RemoteFetchLocalTree>;
  items: RemoteFetchLocalTreeItem[];
};

type RemoteFetchLocalTreeItem = {
  name: string;
  path: string;
  fullPath: string;
  sizeBytes: number | null;
};

export function RemoteFetchLocalTreeNode({
  node,
  depth,
  selectedLocalPaths,
  disabled,
  touch = false,
  isRoot = false,
  onChange,
}: {
  node: RemoteFetchLocalTree;
  depth: number;
  selectedLocalPaths: Set<string>;
  disabled: boolean;
  /** Lays the rows out for a finger; see `FetchSelectionFolderRow`. */
  touch?: boolean;
  isRoot?: boolean;
  onChange: (paths: Set<string>) => void;
}) {
  const [open, setOpen] = useState(isRoot);
  const folders = Array.from(node.children.values()).sort((left, right) => naturalNameCompare(left.name, right.name));
  const items = [...node.items].sort((left, right) => naturalNameCompare(left.name, right.name));
  const descendantPaths = remoteFetchLocalTreeItems(node).map((item) => item.fullPath);
  const childDepth = isRoot ? 0 : depth + 1;
  return (
    <div className={touch ? undefined : "space-y-1"}>
      {!isRoot && (
        <FetchSelectionFolderRow
          name={node.name}
          title={node.path}
          depth={depth}
          open={open}
          empty={folders.length === 0 && items.length === 0}
          selected={descendantPaths.filter((path) => selectedLocalPaths.has(path)).length}
          total={descendantPaths.length}
          disabled={disabled}
          touch={touch}
          onToggleOpen={() => setOpen((value) => !value)}
          onToggle={() => onChange(withAllToggled(selectedLocalPaths, descendantPaths))}
        />
      )}
      {open &&
        folders.map((child) => (
          <RemoteFetchLocalTreeNode
            key={child.path}
            node={child}
            depth={childDepth}
            selectedLocalPaths={selectedLocalPaths}
            disabled={disabled}
            touch={touch}
            onChange={onChange}
          />
        ))}
      {open &&
        items.map((item) => (
          <FetchSelectionFileRow
            key={item.fullPath}
            name={item.name}
            title={item.fullPath}
            depth={childDepth}
            icon={<HardDrive className="h-4 w-4 shrink-0 text-muted-foreground" />}
            sizeBytes={item.sizeBytes}
            checked={selectedLocalPaths.has(item.fullPath)}
            disabled={disabled}
            touch={touch}
            onCheckedChange={(checked) => onChange(withPath(selectedLocalPaths, item.fullPath, checked))}
          />
        ))}
    </div>
  );
}

export function RemoteSelectionNode({
  node,
  depth,
  selectedPaths,
  planByPath,
  disabled,
  touch = false,
  isRoot = false,
  onChange,
}: {
  node: TreeNode;
  depth: number;
  selectedPaths: Set<string>;
  planByPath: Map<string, RemoteWorkSavePlanItem>;
  disabled: boolean;
  /** Lays the rows out for a finger; see `FetchSelectionFolderRow`. */
  touch?: boolean;
  isRoot?: boolean;
  onChange: (paths: Set<string>) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(isRoot);
  const folders = Array.from(node.children.values()).sort((left, right) => naturalNameCompare(left.name, right.name));
  const files = [...node.files].sort((left, right) => naturalNameCompare(left.title, right.title));
  const nodePaths = remoteSelectablePaths(node);
  const childDepth = isRoot ? 0 : depth + 1;
  return (
    <div className={touch ? undefined : "space-y-1"}>
      {!isRoot && (
        <FetchSelectionFolderRow
          name={node.name}
          title={node.name}
          depth={depth}
          open={open}
          empty={folders.length === 0 && files.length === 0}
          selected={nodePaths.filter((path) => selectedPaths.has(path)).length}
          total={nodePaths.length}
          disabled={disabled}
          touch={touch}
          onToggleOpen={() => setOpen((value) => !value)}
          onToggle={() => onChange(withAllToggled(selectedPaths, nodePaths))}
        />
      )}
      {open &&
        folders.map((child) => (
          <RemoteSelectionNode
            key={child.path}
            node={child}
            depth={childDepth}
            selectedPaths={selectedPaths}
            planByPath={planByPath}
            disabled={disabled}
            touch={touch}
            onChange={onChange}
          />
        ))}
      {open &&
        files.map((file) => {
          const path = file.sourcePath;
          const plan = planByPath.get(path);
          return (
            <FetchSelectionFileRow
              key={path}
              name={file.title}
              title={file.title}
              depth={childDepth}
              icon={fileIcon(file)}
              sizeBytes={file.sizeBytes}
              mark={
                plan?.targetConflict && (
                  <span
                    className="max-w-40 shrink-0 truncate text-xs text-error-foreground"
                    title={targetConflictText(plan)}
                  >
                    {t("remoteFetch.actionConflict")}
                  </span>
                )
              }
              checked={selectedPaths.has(path)}
              disabled={disabled}
              touch={touch}
              onCheckedChange={(checked) => onChange(withPath(selectedPaths, path, checked))}
            />
          );
        })}
    </div>
  );
}

function withPath(selected: ReadonlySet<string>, path: string, included: boolean) {
  const next = new Set(selected);
  if (included) next.add(path);
  else next.delete(path);
  return next;
}

/** Selects every path, or clears them when all are selected. */
function withAllToggled(selected: ReadonlySet<string>, paths: readonly string[]) {
  const clear = paths.length > 0 && paths.every((path) => selected.has(path));
  const next = new Set(selected);
  for (const path of paths) {
    if (clear) next.delete(path);
    else next.add(path);
  }
  return next;
}

export function buildRemoteFetchLocalTree(plan?: RemoteWorkSavePlan | null) {
  const root: RemoteFetchLocalTree = { name: "", path: "", children: new Map(), items: [] };
  const localFiles = plan?.localFiles ?? [];
  const rootPrefix = commonLocalPathPrefix(localFiles.map((file) => file.path));
  for (const file of localFiles) {
    const displayPath = trimLocalRootPrefix(file.path, rootPrefix);
    const parts = displayPath.split(/[\\/]+/).filter(Boolean);
    let cursor = root;
    let cursorPath = "";
    for (const folder of parts.slice(0, -1)) {
      cursorPath = cursorPath ? `${cursorPath}/${folder}` : folder;
      let child = cursor.children.get(folder);
      if (!child) {
        child = { name: folder, path: cursorPath, children: new Map(), items: [] };
        cursor.children.set(folder, child);
      }
      cursor = child;
    }
    cursor.items.push({
      name: parts[parts.length - 1] ?? file.path,
      path: displayPath,
      fullPath: file.path,
      sizeBytes: file.sizeBytes,
    });
  }
  return root;
}

function remoteFetchLocalTreeItems(node: RemoteFetchLocalTree): RemoteFetchLocalTreeItem[] {
  return [...node.items, ...Array.from(node.children.values()).flatMap(remoteFetchLocalTreeItems)];
}

function commonLocalPathPrefix(paths: string[]) {
  if (paths.length === 0) return "";
  const splitPaths = paths.map((path) =>
    path
      .split(/[\\/]+/)
      .filter(Boolean)
      .slice(0, -1),
  );
  const prefix: string[] = [];
  for (let index = 0; ; index += 1) {
    const segment = splitPaths[0]?.[index];
    if (!segment || splitPaths.some((parts) => parts[index] !== segment)) break;
    prefix.push(segment);
  }
  return prefix.length <= 1 ? "" : prefix.join("/");
}

function trimLocalRootPrefix(path: string, prefix: string) {
  const normalized = path.replace(/\\/g, "/");
  if (!prefix) return normalized;
  const normalizedPrefix = normalized.startsWith("/") && !prefix.startsWith("/") ? `/${prefix}` : prefix;
  if (normalized === normalizedPrefix) return normalized.split("/").pop() ?? normalized;
  return normalized.startsWith(`${normalizedPrefix}/`) ? normalized.slice(normalizedPrefix.length + 1) : normalized;
}

export function remoteFetchCurrentEditionCode(plan: RemoteWorkSavePlan | null | undefined, activeEditionCode?: string) {
  const active = (activeEditionCode ?? "").trim();
  if (!plan) return active;
  const activeEdition = plan.preparation.editions.find(
    (edition) => edition.primaryCode.toUpperCase() === active.toUpperCase(),
  );
  if (activeEdition) return activeEdition.primaryCode;
  const plannedEdition = plan.preparation.editions.find(
    (edition) => edition.primaryCode.toUpperCase() === plan.primaryCode.toUpperCase(),
  );
  return plannedEdition?.primaryCode ?? plan.primaryCode;
}

function fetchResultActionVariant(action: string) {
  switch (action) {
    case "cache_download":
      return "info" as const;
    case "cache_hit":
      return "success" as const;
    case "copy_local":
      return "secondary" as const;
    case "conflict":
      return "error" as const;
    default:
      return "outline" as const;
  }
}

function fetchResultActionKey(action: string) {
  switch (action) {
    case "preview":
      return "remoteFetch.actionPreview";
    case "skip":
      return "remoteFetch.actionKeep";
    case "copy_local":
      return "remoteFetch.actionLocal";
    case "cache_hit":
      return "remoteFetch.actionCached";
    case "cache_download":
      return "remoteFetch.actionAdd";
    case "conflict":
      return "remoteFetch.actionConflict";
    case "exclude":
      return "remoteFetch.actionExcluded";
    default:
      return action;
  }
}

export function translationKindLabel(kind: string, translate?: (key: string) => string) {
  const key = (() => {
    switch (kind) {
      case "origin":
        return "remoteFetch.origin";
      case "official":
        return "remoteFetch.official";
      case "community":
        return "remoteFetch.community";
      case "third_party":
        return "remoteFetch.thirdParty";
      default:
        return "remoteFetch.unknown";
    }
  })();
  if (translate) return translate(key);
  switch (kind) {
    case "origin":
      return "Origin";
    case "official":
      return "Official";
    case "community":
      return "Community";
    case "third_party":
      return "Third-party";
    default:
      return "Unknown";
  }
}

export function languageLabel(value: string, translate?: (key: string) => string) {
  const normalizedValue = value.trim();
  const key = (() => {
    switch (normalizedValue.toLowerCase()) {
      case "ja":
      case "ja-jp":
      case "jpn":
        return "metadata.japanese";
      case "en":
      case "en-us":
      case "eng":
        return "metadata.english";
      case "zh":
      case "zh-cn":
      case "chi_hans":
        return "metadata.simplifiedChinese";
      case "zh-tw":
      case "chi_hant":
        return "metadata.traditionalChinese";
      case "ko":
      case "ko-kr":
      case "ko_kr":
        return "metadata.korean";
      default:
        return "remoteFetch.unknown";
    }
  })();
  if (translate && key !== "remoteFetch.unknown") return translate(key);
  if (normalizedValue === "") return translate ? translate("remoteFetch.unknown") : "Unknown";
  switch (normalizedValue.toLowerCase()) {
    case "ja":
    case "ja-jp":
    case "jpn":
      return "Japanese";
    case "en":
    case "en-us":
    case "eng":
      return "English";
    case "zh":
    case "zh-cn":
    case "chi_hans":
      return "Simplified Chinese";
    case "zh-tw":
    case "chi_hant":
      return "Traditional Chinese";
    case "ko":
    case "ko-kr":
    case "ko_kr":
      return "Korean";
    default:
      return normalizedValue;
  }
}

function kindIcon(kind: string, sizeClass: string) {
  const className = `${sizeClass} text-muted-foreground`;
  if (kind === "audio") return <FileAudio className={className} />;
  if (kind === "video") return <FileVideo className={className} />;
  if (kind === "image") return <ImageIcon className={className} />;
  return <FileText className={className} />;
}

export function FetchPaneEmpty({ label }: { label: string }) {
  return (
    <div className="grid min-h-32 place-items-center rounded-md border border-dashed p-4 text-center text-xs text-muted-foreground">
      {label}
    </div>
  );
}
