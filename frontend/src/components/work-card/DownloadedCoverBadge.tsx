import { ArrowDownToLine, CheckCircle2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useOfflineWorkState } from "@/hooks/useOfflineDownloads";
import { cn } from "@/lib/tailwindClassNames";

import { coverChipClassName } from "./coverChip";

/**
 * Marks a work this device keeps a download of; Android only, since no other
 * shell downloads. A download still in progress shows its arrow instead.
 */
export function DownloadedCoverBadge({
  code,
  className,
  compact = false,
}: {
  code: string;
  className?: string;
  compact?: boolean;
}) {
  const { t } = useTranslation();
  const state = useOfflineWorkState(code);
  if (!state) return null;
  const complete = state === "complete";
  const label = complete ? t("offline.downloaded") : t("offline.downloading");
  const Icon = complete ? CheckCircle2 : ArrowDownToLine;
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className={cn(
        coverChipClassName,
        "justify-center px-0",
        compact ? "h-5 w-5" : "w-6",
        complete && "text-primary",
        className,
      )}
    >
      <Icon className={compact ? "h-3 w-3" : "h-3.5 w-3.5"} aria-hidden="true" />
    </span>
  );
}
