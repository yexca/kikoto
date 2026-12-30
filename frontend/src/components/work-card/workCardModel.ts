import type { ReactNode } from "react";

import i18n from "@/i18n";
import type { ListeningStatus, UserTag, VoiceCredit } from "@/lib/api";

export type WorkCardBadge = {
  key?: string;
  label: string;
  variant?: "default" | "secondary" | "outline" | "warning";
  title?: string;
  onClick?: () => void;
};

export type WorkCardViewModel = {
  titleSource?: string;
  code: string;
  title: string;
  circle: string;
  /** False when the card knows no credits, such as a watched code outside the library; the credit line is left out. */
  credits?: boolean;
  circleExternalId?: string;
  ageRating?: string;
  voiceActors?: string[];
  voiceCredits?: VoiceCredit[];
  coverUrl?: string;
  rating?: number | null;
  ratingCount?: number | null;
  sales?: number | null;
  regularPrice?: number | null;
  price?: number | null;
  priceCurrency?: string;
  series?: string | null;
  hasLyrics?: boolean;
  hasPlaybackHistory?: boolean;
  dlsiteTags: WorkCardBadge[];
  userTags?: WorkCardBadge[];
  sourceBadges: WorkCardBadge[];
  /** Icon-only marks rely on the label for their title and accessible name. */
  sourceBadgeStyle?: CoverSourceBadgeStyle;
  /** False when an empty mark list is intentional rather than a missing source. */
  sourceUnavailableFallback?: boolean;
  /** False when the cover shows no source marks, so DLTree listings are neither shown nor asked for. */
  listedSources?: boolean;
  recommended?: boolean;
  /** Scores at or above the personal threshold keep the emphasized chip. */
  recommendationHighlighted?: boolean;
  recommendationScore?: number;
  recommendationRevealDelay?: number;
  /** A short label at the cover's top-left, such as a smart list's new work. A recommendation chip takes its place. */
  coverMark?: string;
  /** Last listening position, shown by the compact and simple layouts. */
  progress?: WorkCardProgress | null;
  /** The viewer's quick mark. A simple card states it on the cover, since its action row is not on show. */
  mark?: ListeningStatus;
};

export type WorkCardProgress = {
  percent: number;
  label: string;
};

export type CoverSourceBadgeStyle = "label" | "icon";

export type WorkCardShellProps = {
  work: WorkCardViewModel;
  selection?: ReactNode;
  footer?: ReactNode;
  canOpen?: boolean;
  /**
   * The address `onOpen` opens, which makes the card a link. A card without
   * one stays a button.
   */
  href?: string | null;
  onOpen?: () => void;
  onCircleOpen?: (externalId: string) => void;
  onVoiceOpen?: (name: string) => void;
  onSeriesOpen?: () => void;
  onTagOpen?: (tag: string) => void;
  onRecommendationOpen?: () => void;
};

export function dlsiteTagBadges(tags: string[]): WorkCardBadge[] {
  return tags.map((tag) => ({ key: `dlsite:${tag}`, label: tag, variant: "outline" }));
}

export function userTagBadges(tags: UserTag[], onOpen?: (tag: string) => void): WorkCardBadge[] {
  return tags.map((tag) => ({
    key: `user:${tag.id}`,
    label: tag.name,
    title: i18n.t("workCard.myTag", { name: tag.name }),
    variant: "secondary",
    onClick: onOpen ? () => onOpen(tag.name) : undefined,
  }));
}
