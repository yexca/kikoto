import { Link2, RefreshCw } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { metadataSourceGroups } from "@/features/work-detail/metadataPresentationModel";
import { formatDateTime } from "@/features/work-detail/workDetailHelpers";
import i18n from "@/i18n";
import type { WorkMetadataSyncStatus } from "@/lib/api";

/** Says when a work's metadata is missing, not synced yet, or filled from a remote source. */
export function MetadataSyncNotice({
  sync,
  canSync,
  busy,
  onSync,
  onLink,
}: {
  sync?: WorkMetadataSyncStatus;
  canSync: boolean;
  busy: boolean;
  onSync?: () => void;
  onLink?: () => void;
}) {
  const status = sync?.status;
  const checkedAt = sync?.checkedAt ?? "";
  if (status !== "not_synced" && status !== "not_found" && status !== "remote_fallback") return null;
  const unavailable = status === "not_found";
  const filled = status === "remote_fallback";
  const sourceGroups = metadataSourceGroups(sync?.fields);
  return (
    <Notice
      className="sm:col-span-2"
      data-testid="metadata-sync-notice"
      role="status"
      aria-live="polite"
      tone={unavailable ? "warning" : "neutral"}
      title={
        filled
          ? i18n.t("libraryDetail.metadataRemoteFallback")
          : unavailable
            ? i18n.t("libraryDetail.metadataUnavailable")
            : i18n.t("libraryDetail.metadataNotSynced")
      }
      action={
        <>
          {(unavailable || filled) && onLink && (
            <Button variant="outline" size="sm" onClick={onLink}>
              <Link2 className="h-4 w-4" />
              {i18n.t("libraryDetail.useOtherWorkMetadata")}
            </Button>
          )}
          {!unavailable && canSync && onSync && (
            <Button variant="outline" size="sm" onClick={onSync} disabled={busy}>
              <RefreshCw className={`h-4 w-4 ${busy ? "animate-spin" : ""}`} />
              {busy ? i18n.t("sheets.refreshingVoiceMetadata") : i18n.t("sheets.metadataRefresh")}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-1 text-xs text-muted-foreground">
        {(filled || unavailable) && (
          <p>
            {filled
              ? i18n.t("libraryDetail.metadataRemoteFallbackDescription", { source: sync?.source ?? "" })
              : i18n.t("libraryDetail.metadataNotRecorded")}
          </p>
        )}
        {sourceGroups.map((group) => (
          <p key={group.source}>
            {i18n.t("libraryDetail.metadataFieldSources", {
              source: group.source,
              fields: group.fields
                .map((field) => i18n.t(`libraryDetail.metadataFields.${field}`, { defaultValue: "" }))
                .filter(Boolean)
                .join(i18n.t("libraryDetail.metadataFieldSeparator")),
            })}
          </p>
        ))}
        {checkedAt && (
          <p>
            {i18n.t("common.checking")} {formatDateTime(checkedAt)}
          </p>
        )}
      </div>
    </Notice>
  );
}
