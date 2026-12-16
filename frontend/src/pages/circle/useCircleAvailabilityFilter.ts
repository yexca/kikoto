import { useEffect, useState } from "react";
import type { TFunction } from "i18next";

import { circleAvailabilityFromSearch, type CircleAvailabilityFilter } from "@/pages/circle/circleWorkModel";

/** `listed` shows only while a list source is enabled, which the circle's `listedWorks` says. */
export function circleAvailabilityOptions(
  t: TFunction,
  listed: boolean,
): readonly { value: CircleAvailabilityFilter; label: string }[] {
  return [
    { value: "all", label: t("detailActions.allWorks") },
    { value: "available", label: t("content.available") },
    { value: "unavailable", label: t("detailActions.unavailable") },
    { value: "local", label: t("detailActions.local") },
    { value: "remote", label: t("detailActions.remote") },
    ...(listed ? [{ value: "listed" as const, label: t("detailActions.listed") }] : []),
  ];
}

/**
 * The circle's catalog availability filter. A link that names one, such as a
 * circle opened from Listed (`?availability=listed`), sets it and leaves the
 * address plain.
 */
export function useCircleAvailabilityFilter(externalId: string) {
  const [filter, setFilter] = useState<CircleAvailabilityFilter>(
    () => circleAvailabilityFromSearch(window.location.search) ?? "all",
  );
  useEffect(() => {
    const linked = circleAvailabilityFromSearch(window.location.search);
    if (!linked) return;
    setFilter(linked);
    const params = new URLSearchParams(window.location.search);
    params.delete("availability");
    window.history.replaceState(
      window.history.state,
      "",
      `${window.location.pathname}${params.size ? `?${params}` : ""}${window.location.hash}`,
    );
  }, [externalId]);
  return [filter, setFilter] as const;
}
