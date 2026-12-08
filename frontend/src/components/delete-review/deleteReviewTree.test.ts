import { describe, expect, it } from "vitest";

import { buildDeleteReviewTree, type DeleteReviewTreeNode } from "./deleteReviewTree";

function outline(nodes: DeleteReviewTreeNode[], depth = 0): string[] {
  return nodes.flatMap((node) => [
    `${"  ".repeat(depth)}${node.name}${node.labels.length ? ` [${node.labels.join(",")}]` : ""}${
      node.contentLabel ? ` <${node.contentLabel}>` : ""
    }${node.count ? ` ${node.count}` : ""}`,
    ...outline(node.children, depth + 1),
  ]);
}

describe("buildDeleteReviewTree", () => {
  it("lists every deleted path, folders first, with chains of folders on one row and shared labels on their folder", () => {
    const tree = buildDeleteReviewTree([
      { label: "Local", path: "/data/Library/RJ00000000/wav/02.wav" },
      { label: "Local", path: "/data/Library/RJ00000000/wav/01.wav" },
      { label: "Local", path: "/data/Library/RJ00000000/cover.jpg" },
      { label: "Local", path: "/data/Library/RJ00000000/bonus/extra/notes.txt" },
      { label: "Cache", path: "/cache/source/RJ00000000/01.mp3" },
      { label: "Work root", path: "/data/Library/RJ00000000", folder: true },
    ]);

    expect(outline(tree)).toEqual([
      "/data/Library/RJ00000000 [Work root] <Local> 4",
      "  bonus/extra <Local> 1",
      "    notes.txt [Local]",
      "  wav <Local> 2",
      "    01.wav [Local]",
      "    02.wav [Local]",
      "  cover.jpg [Local]",
      "/cache/source/RJ00000000/01.mp3 [Cache]",
    ]);
  });

  it("gives a folder no shared label when what it holds differs", () => {
    const [root] = buildDeleteReviewTree([
      { label: "Local", path: "Work/01.wav" },
      { label: "Cache", path: "Work/02.mp3" },
    ]);
    expect(root.contentLabel).toBeNull();
    expect(root.count).toBe(2);
  });

  it("shows a lone deleted item by its whole path", () => {
    expect(outline(buildDeleteReviewTree([{ path: "Trip/Beach.png" }]))).toEqual(["Trip/Beach.png"]);
    const [folder] = buildDeleteReviewTree([{ path: "Trip", folder: true }]);
    expect(folder).toMatchObject({ name: "Trip", folder: true, children: [] });
  });
});
