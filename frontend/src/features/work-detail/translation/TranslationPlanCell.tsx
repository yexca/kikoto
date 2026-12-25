import { Check } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/tailwindClassNames";
import { UnavailableMark } from "./LyricsTranslationMatrix";

/**
 * What one language lacks in one category: nothing, what is sent, or × when
 * the model cannot translate it. Dimmed while the category is not sent.
 */
export function TranslationPlanCell({
  missing,
  complete,
  unavailable,
  noneChosen = false,
  active,
  sent,
  origin,
  note,
}: {
  /** What is sent. */
  missing: number;
  /** Whether nothing is missing. */
  complete: boolean;
  /** Whether the chosen model cannot translate what is missing. */
  unavailable: boolean;
  /** Whether what is missing is left out cell by cell. */
  noneChosen?: boolean;
  active: number;
  sent: boolean;
  origin: boolean;
  note?: string;
}) {
  const { t } = useTranslation();
  if (origin) return <span className="text-xs text-muted-foreground">{t("aiTranslation.originalNames")}</span>;
  return (
    <span className="inline-flex flex-col items-center gap-0.5">
      {complete ? (
        <span className="text-success-foreground" title={t("aiTranslation.nothingMissing")}>
          <Check className="h-4 w-4" aria-hidden="true" />
          <span className="sr-only">{t("aiTranslation.nothingMissing")}</span>
        </span>
      ) : unavailable ? (
        <UnavailableMark />
      ) : noneChosen ? (
        <span className="text-xs text-muted-foreground">{t("aiTranslation.noneChosen")}</span>
      ) : (
        <span className={cn("tabular-nums", sent ? "text-warning-foreground" : "text-muted-foreground")}>
          {t("aiTranslation.missingCount", { count: missing })}
        </span>
      )}
      {active > 0 && (
        <Badge variant="info" className="px-1.5 py-0 text-2xs">
          {t("aiTranslation.activeCount", { count: active })}
        </Badge>
      )}
      {note && <span className="text-2xs text-muted-foreground">{note}</span>}
    </span>
  );
}
