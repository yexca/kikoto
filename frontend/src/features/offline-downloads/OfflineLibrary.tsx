import { CloudOff, Search } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { Card, CardContent } from "@/components/ui/card";
import { Input, NativeSelect } from "@/components/ui/input";
import { useOfflineDownloads } from "@/hooks/useOfflineDownloads";
import { offlineCoverURL, type OfflineWorkSummary } from "@/lib/offlineStore";
import { getStoredServerURL } from "@/lib/serverConfig";

import {
  OFFLINE_LIBRARY_SORTS,
  offlineLibraryWorks,
  offlineProgressPercent,
  type OfflineLibrarySort,
} from "./offlineLibraryModel";

/**
 * The works downloaded to this device, searched and sorted on the device. It
 * is the Library while offline, and the Library's Downloaded filter online.
 */
export function OfflineLibrary({ onOpen }: { onOpen: (primaryCode: string) => void }) {
  const { t } = useTranslation();
  const { works, loaded } = useOfflineDownloads();
  const [query, setQuery] = useState("");
  const [sort, setSort] = useState<OfflineLibrarySort>("downloaded");
  const shown = useMemo(() => offlineLibraryWorks(works, query, sort), [query, sort, works]);
  const serverUrl = getStoredServerURL();

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <label className="relative min-w-0 flex-1">
          <Search
            className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
            aria-hidden="true"
          />
          <Input
            className="w-full pl-9"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t("offline.searchDownloads")}
            aria-label={t("offline.searchDownloads")}
          />
        </label>
        <NativeSelect
          className="w-auto"
          value={sort}
          aria-label={t("offline.sortLabel")}
          onChange={(event) => setSort(event.target.value as OfflineLibrarySort)}
        >
          {OFFLINE_LIBRARY_SORTS.map((value) => (
            <option key={value} value={value}>
              {t(`offline.sort.${value}`)}
            </option>
          ))}
        </NativeSelect>
      </div>
      {loaded && shown.length === 0 && (
        <p className="py-8 text-center text-sm text-muted-foreground">
          {works.length === 0 ? t("offline.noDownloads") : t("offline.noMatches")}
        </p>
      )}
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
        {shown.map((work) => (
          <li key={work.primaryCode}>
            <OfflineWorkCard work={work} serverUrl={serverUrl} onOpen={() => onOpen(work.primaryCode)} />
          </li>
        ))}
      </ul>
    </div>
  );
}

function OfflineWorkCard({
  work,
  serverUrl,
  onOpen,
}: {
  work: OfflineWorkSummary;
  serverUrl: string;
  onOpen: () => void;
}) {
  const { t } = useTranslation();
  const percent = offlineProgressPercent(work);
  const unavailable = work.serverUnavailable !== null && work.serverUnavailable === serverUrl;
  return (
    <Card className="h-full overflow-hidden transition-colors hover:border-primary/40">
      <button type="button" className="flex h-full w-full flex-col text-left" onClick={onOpen}>
        <div className="aspect-[4/3] w-full bg-muted">
          {work.hasCover && (
            <img src={offlineCoverURL(work.primaryCode)} alt="" loading="lazy" className="h-full w-full object-cover" />
          )}
        </div>
        <CardContent className="flex flex-1 flex-col gap-1 p-3">
          <span className="text-xs text-muted-foreground">{work.primaryCode}</span>
          <span className="line-clamp-2 text-sm font-medium">{work.title || work.primaryCode}</span>
          {work.circle && <span className="truncate text-xs text-muted-foreground">{work.circle}</span>}
          <span className="mt-auto flex flex-wrap gap-1 pt-1">
            {work.state !== "complete" && (
              <Badge variant="info">
                {percent === null
                  ? t(`offline.states.${work.state}`)
                  : t("offline.stateWithPercent", { state: t(`offline.states.${work.state}`), percent })}
              </Badge>
            )}
            {unavailable && (
              <Badge variant="warning" className="gap-1">
                <CloudOff className="h-3 w-3" aria-hidden="true" />
                {t("offline.unavailableOnServer")}
              </Badge>
            )}
          </span>
        </CardContent>
      </button>
    </Card>
  );
}
