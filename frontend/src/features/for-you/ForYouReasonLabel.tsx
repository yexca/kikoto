import {
  Bookmark,
  CirclePause,
  Headphones,
  History,
  MicVocal,
  Sparkles,
  Star,
  Tag,
  TrendingUp,
  Users,
  type LucideIcon,
} from "lucide-react";
import { useTranslation } from "react-i18next";

import { formatRating } from "@/components/work-card/workCardFormat";
import { useLocale } from "@/i18n/LocaleProvider";
import type { ForYouReason } from "@/lib/forYouApi";

import { forYouReasonText } from "./forYouModel";

// What a reason rests on: the circle, voice, or tag it names, a rating, or a past play.
const REASON_ICONS: Record<ForYouReason["kind"], LucideIcon> = {
  liked_circle: Users,
  new_circle: Users,
  liked_voice: MicVocal,
  new_voice: MicVocal,
  liked_tag: Tag,
  rare_tag: Tag,
  want: Bookmark,
  dlsite_rating: Star,
  popular: TrendingUp,
  unexplored: Headphones,
  since_played: History,
  unfinished: CirclePause,
};

/**
 * Why a work was drawn, as the line above its card: the reason's mark in the
 * accent and its sentence at body weight, since the reason is what the card
 * is there for. An unknown kind from a newer server still shows its sentence,
 * under `fallbackIcon`.
 */
export function ForYouReasonLabel({
  reason,
  fallbackIcon = Sparkles,
}: {
  reason: ForYouReason;
  fallbackIcon?: LucideIcon;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const text = forYouReasonText(reason, t, (value) => formatRating(value, resolvedLocale));
  const Icon = REASON_ICONS[reason.kind] ?? fallbackIcon;
  return (
    <span className="flex min-w-0 items-center gap-1.5 font-medium text-foreground/85" title={text}>
      <Icon className="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
      <span className="truncate">{text}</span>
    </span>
  );
}
