import { useTranslation } from "react-i18next";

import { Skeleton } from "@/components/ui/skeleton";
import { WorkCollectionLoadingState } from "@/components/work-collection/WorkCollectionLoadingState";

export function VoiceDetailSkeleton() {
  const { t } = useTranslation();
  return (
    <div className="space-y-5">
      <Skeleton reveal className="h-8 w-32" />
      <section className="flex items-start gap-4 border-b pb-5">
        <Skeleton reveal className="h-16 w-16 shrink-0 rounded-xl lg:h-[5.5rem] lg:w-[5.5rem]" />
        <div className="min-w-0 flex-1 space-y-2">
          <Skeleton reveal className="h-4 w-24" />
          <Skeleton reveal className="h-8 w-64 max-w-full" />
          <div className="flex flex-wrap gap-1.5">
            {Array.from({ length: 3 }, (_, index) => (
              <Skeleton reveal key={index} className="h-5 w-16" />
            ))}
          </div>
        </div>
      </section>
      <WorkCollectionLoadingState label={t("creatorBrowse.loadingVoiceWorks")} />
    </div>
  );
}
