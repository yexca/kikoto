import { useTranslation } from "react-i18next";

import { filterChipClassName } from "@/components/ui/segmented";

/** Whether a Discover view keeps only works a list source lists, plus those the library holds locally. */
export type ListedOnlyFilter = { on: boolean; onChange: (on: boolean) => void };

/**
 * The Listed only switch of New releases and Rankings, a filter chip like
 * their other switches. The server applies it, so pages stay whole.
 */
export function ListedOnlySwitch({ filter }: { filter: ListedOnlyFilter }) {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      role="switch"
      aria-checked={filter.on}
      className={filterChipClassName(filter.on)}
      onClick={() => filter.onChange(!filter.on)}
    >
      {t("subscriptions.listed.listedOnly")}
    </button>
  );
}
