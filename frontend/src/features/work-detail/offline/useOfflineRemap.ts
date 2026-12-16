import { useEffect, useRef } from "react";

import { useOfflineWork } from "@/hooks/useOfflineDownloads";
import { api, type WorkDetail } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { readOfflineWork, remapOfflineWork, setOfflineServerUnavailable } from "@/lib/offlineStore";
import { getStoredServerURL } from "@/lib/serverConfig";

import { remapDownloadedFiles } from "./offlineDownloadModel";

/**
 * Every online open of a downloaded work matches its files to this server
 * again by tree path and size and refreshes the detail snapshot, so playback
 * records progress even after the server renumbered its library. Opening it
 * successfully also clears an earlier "unavailable on server" mark.
 */
export function useOfflineRemap(work: WorkDetail | null) {
  const downloaded = useOfflineWork(work?.primaryCode);
  const present = downloaded !== null;
  const workId = work?.id ?? null;
  const primaryCode = work?.primaryCode ?? null;
  // One remap per open; a work's summary object changes with personal state.
  const remapped = useRef<string | null>(null);
  useEffect(() => {
    if (!work) remapped.current = null;
    if (!present || workId === null || primaryCode === null || !work) return;
    const serverUrl = getStoredServerURL();
    const key = `${serverUrl}\n${workId}`;
    if (!serverUrl || remapped.current === key) return;
    const opened = work;
    return startLoad(async (signal) => {
      const [offline, media] = await Promise.all([readOfflineWork(primaryCode), api.getWorkMedia(workId, signal)]);
      if (!offline || signal.aborted) return;
      const detail: WorkDetail = { ...opened, mediaItems: media.mediaItems };
      const mapping = remapDownloadedFiles({
        work: detail,
        mediaWorkId: media.mediaWorkId,
        serverUrl,
        downloaded: offline.files,
      });
      remapped.current = key;
      await remapOfflineWork(primaryCode, mapping, detail);
      if (offline.serverUnavailable === serverUrl) await setOfflineServerUnavailable(primaryCode, null);
    });
  }, [present, primaryCode, work, workId]);
}

/**
 * A downloaded work the server no longer has, or no longer lets this account
 * see: the copy stays and keeps playing, marked unavailable on this server.
 */
export async function markDownloadUnavailable(primaryCode: string) {
  const serverUrl = getStoredServerURL();
  if (!serverUrl) return;
  await setOfflineServerUnavailable(primaryCode, serverUrl).catch(() => {});
}
