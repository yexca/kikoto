import { naturalNameCompare } from "@/lib/naturalNameOrder";

/** One file or folder a deletion removes, by the path the viewer knows it by. */
export type DeleteReviewItem = {
  /** A short kind, such as Local or Cache, beside the name. */
  label?: string;
  path: string;
  /** The path names a folder that goes with everything in it. */
  folder?: boolean;
};

export type DeleteReviewTreeNode = {
  /** The full path of the row, unique in the tree. */
  path: string;
  /** What the row shows: one name, or a chain of folders that hold nothing else. */
  name: string;
  folder: boolean;
  /** The labels of the items deleted at exactly this path. */
  labels: string[];
  children: DeleteReviewTreeNode[];
  /** How many items are deleted below this folder. */
  count: number;
  /** The label every item below this folder shares, if they share one. */
  contentLabel: string | null;
};

type Draft = {
  name: string;
  path: string;
  folder: boolean;
  /** One entry per item deleted at this path; null for an item without a label. */
  items: (string | null)[];
  children: Map<string, Draft>;
};

function segments(path: string) {
  const parts = path.split(/[\\/]+/).filter(Boolean);
  // An absolute path keeps its leading slash on its first folder.
  if (parts.length > 0 && /^[\\/]/.test(path)) parts[0] = `/${parts[0]}`;
  return parts;
}

function joinName(parent: string, child: string) {
  return parent.endsWith("/") ? `${parent}${child}` : `${parent}/${child}`;
}

/**
 * Lays the deleted paths out as one tree. A chain of folders that hold only
 * the next folder is one row, as is the path to a lone deleted item; a label
 * that every item below a folder shares is given once, on that folder.
 */
export function buildDeleteReviewTree(items: readonly DeleteReviewItem[]): DeleteReviewTreeNode[] {
  const root: Draft = { name: "", path: "", folder: true, items: [], children: new Map() };
  for (const item of items) {
    const parts = segments(item.path);
    if (parts.length === 0) continue;
    let cursor = root;
    for (const part of parts) {
      let next = cursor.children.get(part);
      if (!next) {
        next = {
          name: part,
          path: cursor.path ? joinName(cursor.path, part) : part,
          folder: false,
          items: [],
          children: new Map(),
        };
        cursor.children.set(part, next);
      }
      cursor.folder = true;
      cursor = next;
    }
    cursor.items.push(item.label ?? null);
    if (item.folder) cursor.folder = true;
  }
  return finishChildren(root, true).map(({ node }) => node);
}

type Finished = {
  node: DeleteReviewTreeNode;
  /** The labels of every item at and below the row. */ all: (string | null)[];
};

function finishChildren(parent: Draft, top: boolean): Finished[] {
  return [...parent.children.values()]
    .map((draft) => finish(compact(draft, top)))
    .sort(
      (left, right) =>
        Number(right.node.folder) - Number(left.node.folder) || naturalNameCompare(left.node.name, right.node.name),
    );
}

/**
 * A folder that deletes nothing itself and holds one folder is shown with it;
 * at the top, the chain runs down to a lone deleted item, file or folder.
 */
function compact(draft: Draft, top: boolean): Draft {
  let node = draft;
  for (;;) {
    const only = node.children.size === 1 ? [...node.children.values()][0] : undefined;
    if (!only || node.items.length > 0 || (!top && !only.folder)) return node;
    node = { ...only, name: joinName(node.name, only.name) };
  }
}

function finish(draft: Draft): Finished {
  const children = finishChildren(draft, false);
  const below = children.flatMap((child) => child.all);
  const shared = below.length > 0 && below.every((label) => label !== null && label === below[0]) ? below[0] : null;
  return {
    node: {
      path: draft.path,
      name: draft.name,
      folder: draft.folder,
      labels: [...new Set(draft.items.filter((label): label is string => label !== null))],
      children: children.map((child) => child.node),
      count: below.length,
      contentLabel: shared,
    },
    all: [...draft.items, ...below],
  };
}
