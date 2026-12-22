import { lazyDialog } from "@/components/lazyDialog";
import type { RemoteFetchWorkspace } from "@/features/work-detail/workflows/useRemoteFetchWorkspace";

const remoteFetchWorkspace = lazyDialog(
  () =>
    import("@/features/work-detail/workflows/RemoteFetchWorkspaceDialog").then(
      (module) => module.RemoteFetchWorkspaceDialog,
    ),
  ({ workspace }) => workspace.close(),
);

export const preloadRemoteFetchWorkspaceDialog = remoteFetchWorkspace.preload;

/** Renders the fetch workspace dialog while its workspace has a draft. */
export function LazyRemoteFetchWorkspaceDialog({ workspace }: { workspace: RemoteFetchWorkspace }) {
  if (workspace.draft === null) return null;
  return <remoteFetchWorkspace.Dialog workspace={workspace} />;
}
