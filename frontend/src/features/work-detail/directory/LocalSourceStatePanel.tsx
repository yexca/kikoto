import { FailureNotice } from "@/components/failure/FailureNotice";
import { LibraryOfflineNotice } from "@/components/library-offline/LibraryOfflineNotice";
import { Button } from "@/components/ui/button";
import {
  type RemoteSourceAvailability,
  remoteSourceCanBrowse,
  type SourceTabInfo,
} from "@/features/work-detail/source/sourceContextModel";
import i18n from "@/i18n";

export function LocalSourceStatePanel({
  status,
  offline = false,
  remoteSources,
  onSelectRemote,
}: {
  status: SourceTabInfo["status"];
  /** The local files are on an offline storage pool rather than missing. */
  offline?: boolean;
  remoteSources: RemoteSourceAvailability[];
  onSelectRemote: (remote: RemoteSourceAvailability) => void;
}) {
  const availableSources = remoteSources.filter((remote) => remoteSourceCanBrowse(remote.summary));
  const fetchButtons = availableSources.map((remote) => (
    <Button key={remote.source.id} variant="outline" size="sm" onClick={() => onSelectRemote(remote)}>
      {i18n.t("detailActions.fetch")} {remote.source.displayName}
    </Button>
  ));
  if (offline) {
    return (
      <div className="space-y-3">
        <LibraryOfflineNotice />
        {fetchButtons.length > 0 && <div className="flex flex-wrap gap-2">{fetchButtons}</div>}
      </div>
    );
  }
  return (
    <FailureNotice
      kind={status === "unavailable" ? "missing" : "temporary"}
      title={i18n.t("libraryDetail.localFilesUnavailable")}
      action={fetchButtons.length > 0 ? fetchButtons : undefined}
    />
  );
}
