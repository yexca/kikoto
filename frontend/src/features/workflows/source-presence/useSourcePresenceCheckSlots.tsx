import { useState } from "react";

import { useAuth } from "@/auth/AuthProvider";
import type { FileSource } from "@/lib/api";
import { openWorkflowRun } from "@/lib/workflowLinks";

import { SourcePresenceCheckDialog } from "./SourcePresenceCheckDialog";
import { SourcePresenceCheckLine } from "./SourcePresenceCheckLine";
import { useSourcePresenceChecks } from "./useSourcePresenceChecks";

/**
 * What a remote source list shows of each source's library work check: the
 * line under the source, the action that opens its check, and that dialog.
 * Running or scheduling a check needs `workflows:run` beside the source
 * settings' own `sources:write`; Demo opens it read-only. The list is read
 * for every viewer who manages sources, so the health a check or sync
 * records reaches `onSources` without the run permission.
 */
export function useSourcePresenceCheckSlots({
  enabled,
  sources,
  readOnly,
  onSources,
}: {
  /** The list is shown to a viewer who manages sources. */
  enabled: boolean;
  sources: FileSource[];
  readOnly: boolean;
  /** Receives every read of the source list. */
  onSources?: (sources: FileSource[]) => void;
}) {
  const auth = useAuth();
  const canRun = auth.demoMode || auth.hasPermission("workflows:run");
  const canOpenActivity = !auth.demoMode && auth.hasPermission("workflows:run");
  const loaded = useSourcePresenceChecks(enabled, onSources);
  const checks = canRun ? loaded.checks : {};
  const refresh = loaded.refresh;
  const [openSourceId, setOpenSourceId] = useState<number | null>(null);
  const openSource = sources.find((source) => source.id === openSourceId) ?? null;
  const openCheck = openSource ? checks[openSource.id] : undefined;
  const openRun = canOpenActivity ? openWorkflowRun : undefined;

  return {
    refresh,
    renderSourceCheck: (source: FileSource) =>
      checks[source.id] ? <SourcePresenceCheckLine check={checks[source.id]} onOpenRun={openRun} /> : null,
    onOpenSourceCheck: canRun ? (source: FileSource) => setOpenSourceId(source.id) : undefined,
    dialog:
      openSource && openCheck ? (
        <SourcePresenceCheckDialog
          source={openSource}
          check={openCheck}
          readOnly={readOnly}
          canOpenActivity={canOpenActivity}
          onChanged={refresh}
          onClose={() => setOpenSourceId(null)}
        />
      ) : null,
  };
}
