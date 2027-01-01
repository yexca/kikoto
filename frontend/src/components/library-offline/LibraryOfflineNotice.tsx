import { HardDrive } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Notice } from "@/components/ui/notice";

/**
 * Says that local files are on a storage pool that is offline now, such as an
 * unmounted disk. Kikoto keeps them as they were and shows them again once the
 * disk is mounted, so nothing here asks the viewer to delete or re-scan them.
 */
export function LibraryOfflineNotice({ detail, className }: { detail?: string; className?: string }) {
  const { t } = useTranslation();
  return (
    <Notice
      role="status"
      tone="warning"
      icon={HardDrive}
      title={t("libraryOffline.title")}
      description={detail ?? t("libraryOffline.description")}
      className={className}
    />
  );
}
