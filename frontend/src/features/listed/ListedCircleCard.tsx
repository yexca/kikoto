import { ImageOff } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { AvailabilityMeter } from "@/components/creator/AvailabilityMeter";
import { Card } from "@/components/ui/card";
import { WorkCardStatusBadge } from "@/components/work-card/WorkCardContext";
import { formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { assetURL, type DLTreeCircle } from "@/lib/api";

/**
 * A circle name of the listed works as a cover-led tile, like a circle in
 * Circles: the cover of one of its works, the name with Following or
 * Often heard, how many works are listed and how many of them the library
 * lacks, and the availability bar with a striped segment for those.
 */
export function ListedCircleCard({ circle, onOpen }: { circle: DLTreeCircle; onOpen: () => void }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const [imageFailed, setImageFailed] = useState(false);
  useEffect(() => setImageFailed(false), [circle.coverUrl]);
  const number = (value: number) => formatNumber(value, resolvedLocale);
  const label = t("subscriptions.listed.circles.meter", {
    local: number(circle.local),
    remote: number(circle.remote),
    unowned: number(circle.unowned),
  });
  const open = t("creator.open", { name: circle.name });
  return (
    <li className="min-w-0">
      <Card className="group/circle flex h-full flex-col overflow-hidden transition-colors hover:border-primary/40">
        <button
          type="button"
          className="relative block aspect-[16/9] w-full shrink-0 overflow-hidden border-b bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
          onClick={onOpen}
          aria-label={open}
          title={open}
        >
          {circle.coverUrl && !imageFailed ? (
            <img
              src={assetURL(circle.coverUrl)}
              alt=""
              className="h-full w-full object-cover transition-transform duration-300 group-hover/circle:scale-[1.03] motion-reduce:transition-none"
              loading="lazy"
              decoding="async"
              onError={() => setImageFailed(true)}
            />
          ) : (
            <span className="flex h-full items-center justify-center bg-secondary text-secondary-foreground">
              <ImageOff className="h-5 w-5" aria-hidden="true" />
            </span>
          )}
        </button>
        <button
          type="button"
          tabIndex={-1}
          className="flex min-w-0 flex-1 flex-col gap-1.5 p-2.5 text-left sm:p-3"
          onClick={onOpen}
        >
          <span className="flex min-w-0 items-center gap-1.5">
            <span className="min-w-0 truncate text-sm font-semibold" title={circle.name}>
              {circle.name}
            </span>
            {circle.followed ? (
              <WorkCardStatusBadge tone="primary">{t("subscriptions.listed.circles.followed")}</WorkCardStatusBadge>
            ) : circle.affinity > 0 ? (
              <WorkCardStatusBadge tone="neutral">{t("subscriptions.listed.circles.often")}</WorkCardStatusBadge>
            ) : null}
          </span>
          <span className="text-xs tabular-nums text-muted-foreground">
            {t("subscriptions.listed.circles.counts", {
              total: number(circle.total),
              unowned: number(circle.unowned),
            })}
          </span>
          <AvailabilityMeter
            className="mt-auto"
            total={circle.total}
            local={circle.local}
            available={circle.local + circle.remote}
            listed={circle.unowned}
            label={label}
          />
        </button>
      </Card>
    </li>
  );
}
