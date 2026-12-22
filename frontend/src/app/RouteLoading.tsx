import { useTranslation } from "react-i18next";

import { BrowseLoadingIndicator } from "@/components/collection/BrowseLoadingIndicator";
import { useDeferredBusy } from "@/hooks/useDeferredBusy";

/**
 * A page whose chunk is still loading. The shell cannot know the page's
 * layout, so it draws no placeholder shape; the page shows its own loading
 * placeholder once it renders. A slow load shows the shared refresh indicator.
 */
export function RouteLoading() {
  const { t } = useTranslation();
  const visible = useDeferredBusy(true, { delayMs: 300 });
  return <BrowseLoadingIndicator refreshing={visible} label={t("app.loadingPage")} />;
}
