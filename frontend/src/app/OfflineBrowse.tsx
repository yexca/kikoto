import { CloudOff } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { PageActiveProvider } from "@/components/pageHeader";
import { DownloadManagement, OfflineLibrary } from "@/features/offline-downloads";
import { currentInternalLocation } from "@/lib/browserHistory";
import type { AppPage } from "@/lib/appRoutes";
import { openWorkDetail } from "@/lib/workDetailNavigation";
import { WorkDetailPage } from "@/pages/WorkDetailPage";
import { settingsPageClassName, settingsPanelClassName } from "@/pages/settingsLocation";

/**
 * Offline mode's pages: Library lists this device's downloads, a work opens
 * from its download, Settings keeps Download management, and every other
 * page waits for the server.
 */
export function OfflineBrowse({
  activePage,
  workDetailOpen,
  onOpenPath,
}: {
  activePage: AppPage | null;
  workDetailOpen: boolean;
  onOpenPath: (path: string) => void;
}) {
  const { t } = useTranslation();
  const ownerPage = activePage === null || activePage === "not-found" ? null : activePage;
  const detailActive = workDetailOpen && ownerPage !== null;
  const shownPage = workDetailOpen ? null : ownerPage;
  const openWork = (primaryCode: string) =>
    openWorkDetail(
      { kind: "known", canonicalCode: primaryCode },
      { returnTo: currentInternalLocation(), returnLabel: t("nav.library") },
    );
  return (
    <>
      <PageActiveProvider value={detailActive}>
        <WorkDetailPage active={detailActive} ownerPage={ownerPage ?? "library"} fallbackLocation="/" offline />
      </PageActiveProvider>
      {shownPage === "library" && (
        <PageActiveProvider value>
          <OfflineLibrary onOpen={openWork} />
        </PageActiveProvider>
      )}
      {shownPage === "settings" && (
        <div className={settingsPageClassName}>
          <div className={settingsPanelClassName}>
            <DownloadManagement onOpenWork={openWork} />
          </div>
        </div>
      )}
      {shownPage !== null && shownPage !== "library" && shownPage !== "settings" && (
        <section className="rounded-lg border bg-card p-6">
          <div className="mb-3 grid h-10 w-10 place-items-center rounded-md bg-secondary text-secondary-foreground">
            <CloudOff className="h-5 w-5" aria-hidden="true" />
          </div>
          <h2 className="text-lg font-semibold">{t("offline.pageUnavailableTitle")}</h2>
          <p className="mt-2 text-sm text-muted-foreground">{t("offline.pageUnavailable")}</p>
          <Button className="mt-4" onClick={() => onOpenPath("/")}>
            {t("offline.openDownloads")}
          </Button>
        </section>
      )}
    </>
  );
}
