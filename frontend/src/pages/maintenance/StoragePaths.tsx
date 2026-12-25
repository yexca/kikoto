import { useTranslation } from "react-i18next";

import { SettingsDisclosure } from "@/components/settings/SettingsSection";
import {
  DATA_PREFIX,
  DEFAULT_CACHE_SUFFIX,
  DEFAULT_SAVE_SUFFIX,
  storagePathPreview,
} from "@/features/sources/remoteSourceModel";
import { type AppSettings, type FileSource } from "@/lib/api";

export function StoragePaths({
  settings,
  remoteSources,
}: {
  settings: AppSettings | null;
  remoteSources: FileSource[];
}) {
  const { t } = useTranslation();
  const defaultSave = settings?.remoteSaveTemplate ?? `${DATA_PREFIX}${DEFAULT_SAVE_SUFFIX}`;
  const rows: Array<[string, string]> = [
    [t("maintenance.paths.localDataRoot"), settings?.dataRoot ?? ""],
    [t("maintenance.paths.cacheRoot"), settings?.cacheRoot ?? ""],
    [
      t("maintenance.paths.remoteCachePreview"),
      storagePathPreview(`${settings?.cacheRoot ?? ""}${DEFAULT_CACHE_SUFFIX}`, "source"),
    ],
    [t("maintenance.paths.remoteSavePreview"), storagePathPreview(defaultSave, "source")],
    ...remoteSources.map((source): [string, string] => [
      source.displayName,
      storagePathPreview(source.config.saveRootTemplate || defaultSave, source.code || "source"),
    ]),
  ];
  return (
    <div className="border-y">
      <SettingsDisclosure title={t("maintenance.paths.title")}>
        {rows.map(([label, value], index) => (
          <label
            key={`${label}:${index}`}
            className="grid gap-1 py-2.5 sm:grid-cols-[12rem_minmax(0,1fr)] sm:items-center"
          >
            <span className="truncate text-xs font-medium text-muted-foreground">{label}</span>
            <input
              className="min-w-0 truncate bg-transparent font-mono text-xs text-foreground outline-none"
              value={value}
              readOnly
            />
          </label>
        ))}
      </SettingsDisclosure>
    </div>
  );
}
