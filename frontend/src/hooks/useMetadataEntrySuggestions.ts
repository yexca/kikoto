import { useEffect, useState } from "react";
import { api, type MetadataCircle, type MetadataTag } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

export function useMetadataEntrySuggestions(kind: "tags" | "circles", query: string) {
  const [result, setResult] = useState<{ key: string; entries: (MetadataTag | MetadataCircle)[]; error: unknown }>({
    key: "",
    entries: [],
    error: null,
  });
  const key = `${kind}:${query.trim()}`;
  useEffect(() => {
    if (!query.trim()) return;
    return startLoad<(MetadataTag | MetadataCircle)[]>(
      (signal) => {
        const options = { query: query.trim(), pageSize: 20, signal };
        return kind === "tags"
          ? api.listMetadataTags({ ...options, includeHidden: true, resolveMerged: true }).then((page) => page.tags)
          : api.listMetadataCircles(options).then((page) => page.circles);
      },
      {
        onSuccess: (entries) => setResult({ key, entries, error: null }),
        onError: (error) => setResult({ key, entries: [], error }),
      },
      { delayMs: 250 },
    );
  }, [key, kind, query]);
  /** Why the search failed; null while it has not. */
  return result.key === key ? result : { entries: [], error: null };
}
