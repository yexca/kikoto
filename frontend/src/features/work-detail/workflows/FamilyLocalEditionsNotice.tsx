import { HardDrive } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Notice } from "@/components/ui/notice";
import { familyLocalEditions } from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import { languageLabel, translationKindLabel } from "@/features/work-detail/workflows/RemoteFetchWorkspaceTrees";
import { formatList } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import type { RemoteFetchPreparation } from "@/lib/api";

/**
 * Says before a Fetch which editions of the work the library already holds, the
 * fetched one included, so another language is not mistaken for a missing work.
 */
export function FamilyLocalEditionsNotice({
  preparation,
  editionCode,
  className,
}: {
  preparation: RemoteFetchPreparation | null | undefined;
  /** The edition the Fetch downloads. */
  editionCode: string;
  className?: string;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const local = familyLocalEditions(preparation, editionCode);
  if (local.length === 0) return null;
  const name = (edition: (typeof local)[number]["edition"]) => {
    const language = edition.metadataLanguage || edition.editionLabel;
    return language.trim() ? languageLabel(language, t) : edition.primaryCode;
  };
  const title = t("remoteFetch.localEditions.title", {
    editions: formatList(Array.from(new Set(local.map(({ edition }) => name(edition)))), resolvedLocale),
  });
  return (
    <Notice as="section" aria-label={title} icon={HardDrive} title={title} className={className}>
      <ul className="space-y-1 text-xs">
        {local.map(({ edition, rootPaths, selected }) => (
          <li key={edition.primaryCode}>
            <span className="font-mono font-medium">{edition.primaryCode}</span>
            {` · ${translationKindLabel(edition.translationKind, t)}`}
            {selected && ` · ${t("remoteFetch.localEditions.selected")}`}
            {rootPaths.map((path) => (
              <span key={path} className="block break-all font-mono text-2xs text-muted-foreground">
                {path}
              </span>
            ))}
          </li>
        ))}
      </ul>
      {!local.some(({ selected }) => selected) && (
        <p className="text-xs text-muted-foreground">{t("remoteFetch.localEditions.keepsBoth")}</p>
      )}
    </Notice>
  );
}
