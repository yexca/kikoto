import { Download } from "lucide-react";
import { useSyncExternalStore } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { OfflineLibrary } from "@/features/offline-downloads";
import { useOfflineDownloads } from "@/hooks/useOfflineDownloads";
import { currentInternalLocation } from "@/lib/browserHistory";
import { cn } from "@/lib/tailwindClassNames";
import { openWorkDetail } from "@/lib/workDetailNavigation";

// The choice lasts while the app stays open, like the toolbar's other filters.
let downloadedOnly = false;
const listeners = new Set<() => void>();

function subscribeDownloadedOnly(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function toggleDownloadedOnly() {
  downloadedOnly = !downloadedOnly;
  listeners.forEach((listener) => listener());
}

/** Whether the local library lists only the works downloaded to this device: Android only, while there are downloads. */
export function useLibraryDownloadedOnly() {
  const { supported, works } = useOfflineDownloads();
  const selected = useSyncExternalStore(subscribeDownloadedOnly, () => downloadedOnly);
  const available = supported && works.length > 0;
  return { available, active: available && selected };
}

/** The Library toolbar's Downloaded only switch; the phone row shows it without a frame. */
export function LibraryDownloadedFilter({ size, phone }: { size: "sm" | "md"; phone: boolean }) {
  const { t } = useTranslation();
  const { available, active } = useLibraryDownloadedOnly();
  if (!available) return null;
  return (
    <Button
      type="button"
      variant={phone ? "quiet" : "toolbar"}
      size="icon-sm"
      className={cn(
        "shrink-0",
        (phone || size === "md") && "h-10 w-10",
        active && "border-primary/30 bg-primary/10 text-primary hover:bg-primary/15 hover:text-primary",
      )}
      aria-pressed={active}
      aria-label={t("offline.downloadedFilter")}
      title={t("offline.downloadedFilter")}
      onClick={toggleDownloadedOnly}
    >
      <Download className="h-4 w-4" aria-hidden="true" />
    </Button>
  );
}

/** The downloaded works in place of the local library's results, searched and sorted on the device. */
export function LibraryDownloadedWorks() {
  const { t } = useTranslation();
  return (
    <OfflineLibrary
      onOpen={(primaryCode) =>
        openWorkDetail(
          { kind: "known", canonicalCode: primaryCode },
          { returnTo: currentInternalLocation(), returnLabel: t("nav.library") },
        )
      }
    />
  );
}
