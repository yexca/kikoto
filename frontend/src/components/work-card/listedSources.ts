import { useCallback, useEffect, useMemo, useSyncExternalStore } from "react";
import { useTranslation } from "react-i18next";

import i18n from "@/i18n";
import { api, ApiError, type DLTreeListing } from "@/lib/api";

import { sortSourceBadges } from "./sourceBadges";
import type { WorkCardBadge, WorkCardViewModel } from "./WorkCardShell";

/**
 * Which DLTree sources list each card's code. Cards ask for their own code;
 * the codes asked for within a moment are sent as one request, and answers
 * are kept for a while, so a page of cards makes one request and a page seen
 * again makes none. Once the server says no DLTree source is enabled, or the
 * viewer may not read listings, nothing more is asked until the page reloads.
 */

const BATCH_DELAY_MS = 40;
const MAX_BATCH = 200;
const ANSWER_TTL_MS = 10 * 60 * 1000;
const NONE: DLTreeListing[] = [];

type Answer = { listings: DLTreeListing[]; at: number };

const answers = new Map<string, Answer>();
const pending = new Set<string>();
const inFlight = new Set<string>();
const listeners = new Map<string, Set<() => void>>();
let stopped = false;
let timer: ReturnType<typeof setTimeout> | null = null;

function notify(code: string) {
  listeners.get(code)?.forEach((listener) => listener());
}

function fresh(code: string) {
  const answer = answers.get(code);
  return answer !== undefined && Date.now() - answer.at < ANSWER_TTL_MS;
}

/** Asks for a code's listings with the other codes asked for within a moment. */
export function requestListedSources(code: string) {
  if (stopped || fresh(code) || inFlight.has(code)) return;
  pending.add(code);
  timer ??= setTimeout(() => void flush(), BATCH_DELAY_MS);
}

async function flush() {
  timer = null;
  const codes = [...pending].slice(0, MAX_BATCH);
  codes.forEach((code) => {
    pending.delete(code);
    inFlight.add(code);
  });
  if (pending.size > 0) timer = setTimeout(() => void flush(), 0);
  if (codes.length === 0) return;
  try {
    const response = await api.getDLTreeListings(codes);
    if (!response.enabled) stopped = true;
    const at = Date.now();
    for (const code of codes) {
      const listings = response.listings.filter((listing) => listing.code === code);
      answers.set(code, { listings: listings.length > 0 ? listings : NONE, at });
    }
  } catch (error) {
    // Listings are a hint on a card: a failed request leaves the cards as
    // they are and their codes unanswered, so a card shown later asks again.
    // Only a viewer who may not read them stops asking.
    if (error instanceof ApiError && (error.status === 401 || error.status === 403)) stopped = true;
  } finally {
    codes.forEach((code) => {
      inFlight.delete(code);
      notify(code);
    });
  }
}

/** Drops kept answers, so cards ask again after a sync or a live check. */
export function forgetListedSources() {
  answers.clear();
  stopped = false;
  [...listeners.keys()].forEach((code) => {
    requestListedSources(code);
  });
}

/** The kept listings of a code; none until its answer arrives. */
export function listedSourcesOf(code: string): DLTreeListing[] {
  return (code && answers.get(code)?.listings) || NONE;
}

/** The listings of one code, asked for once the card shows it. */
export function useListedSources(code: string | undefined): DLTreeListing[] {
  const key = code?.trim().toUpperCase() ?? "";
  const subscribe = useCallback(
    (listener: () => void) => {
      if (!key) return () => undefined;
      const set = listeners.get(key) ?? new Set();
      set.add(listener);
      listeners.set(key, set);
      return () => {
        set.delete(listener);
        if (set.size === 0) listeners.delete(key);
      };
    },
    [key],
  );
  const listings = useSyncExternalStore(subscribe, () => listedSourcesOf(key));
  useEffect(() => {
    if (key) requestListedSources(key);
  }, [key]);
  return listings;
}

/**
 * A cover's source marks: the work's own marks, or the unavailable warning
 * when it has none and an empty list is not intentional, then a "Listed in"
 * mark for each DLTree source that lists the code. A listing says only that
 * an index knows the work, so it never stands in for the warning.
 */
export function coverSourceMarks(
  badges: WorkCardBadge[],
  unavailableFallback: boolean,
  unavailable: WorkCardBadge,
  listings: DLTreeListing[],
): WorkCardBadge[] {
  const own = badges.length > 0 || !unavailableFallback ? badges : [unavailable];
  return listings.length > 0 ? sortSourceBadges([...own, ...listings.map(listedSourceBadge)]) : own;
}

/**
 * A card's cover marks with its listings. A card whose marks are turned off
 * (`listedSources: false`) neither shows nor asks for listings.
 */
export function useCoverSourceMarks(
  work: Pick<WorkCardViewModel, "code" | "sourceBadges" | "sourceUnavailableFallback" | "listedSources">,
): WorkCardBadge[] {
  const { t } = useTranslation();
  const listings = useListedSources(work.listedSources === false ? undefined : work.code);
  const unavailableFallback = work.sourceUnavailableFallback !== false;
  // t changes with the language, so the labels follow it.
  return useMemo(
    () =>
      coverSourceMarks(
        work.sourceBadges,
        unavailableFallback,
        { key: "source:unavailable", label: t("workCard.sourceUnavailable"), variant: "warning" },
        listings,
      ),
    [work.sourceBadges, unavailableFallback, listings, t],
  );
}

export function listedSourceBadge(listing: DLTreeListing): WorkCardBadge {
  return {
    key: `source:listed:${listing.sourceId}`,
    label: i18n.t("workCard.listedIn", { source: listing.displayName }),
    variant: "secondary",
    title: listing.title ?? undefined,
  };
}
