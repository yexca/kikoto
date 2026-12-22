import { useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { toastFromError, useToast } from "@/components/ui/toast";
import i18n from "@/i18n";
import { api, type WorkEntityLink } from "@/lib/api";
import { NAVIGATION_EVENT, historyStateWithReturn } from "@/lib/browserHistory";
import { voiceDetailPath } from "@/lib/voiceRoute";
import type { WorkCardShellProps, WorkCardViewModel } from "./workCardModel";

/**
 * Circle, series, and voice links on a card open the entity page when the card
 * already knows its id, and otherwise resolve the name through the server.
 */
export function useWorkCardEntityActions(
  work: WorkCardViewModel,
  {
    onCircleOpen,
    onVoiceOpen,
    onSeriesOpen,
  }: Pick<WorkCardShellProps, "onCircleOpen" | "onVoiceOpen" | "onSeriesOpen">,
) {
  const toast = useToast();
  const { t } = useTranslation();
  const { demoMode } = useAuth();
  const [resolvingEntity, setResolvingEntity] = useState<WorkEntityLink["kind"] | null>(null);
  const resolveEntity = async (kind: WorkEntityLink["kind"], name = "") => {
    if (!work.code || resolvingEntity) return;
    setResolvingEntity(kind);
    const entityKind = entityKindLabel(kind);
    toast.info(kind === "series" ? t("workCard.loadingSeries") : t("workCard.loadingEntity", { kind: entityKind }));
    try {
      const result = demoMode
        ? await api.lookupWorkEntityLink(work.code, kind, name)
        : await api.resolveWorkEntityLink(work.code, kind, name);
      if (result.route) openEntityRoute(result.route);
    } catch (error) {
      toast.notify(toastFromError(error, t("workCard.couldNotOpenEntity", { kind: entityKind })));
    } finally {
      setResolvingEntity(null);
    }
  };
  const circleOpen = work.circleExternalId
    ? () =>
        onCircleOpen
          ? onCircleOpen(work.circleExternalId as string)
          : openEntityRoute(`/circles/${encodeURIComponent(work.circleExternalId as string)}`)
    : work.circle && work.circle !== "Unknown circle"
      ? () => void resolveEntity("circle", work.circle)
      : undefined;
  const seriesOpen = onSeriesOpen ?? (work.series ? () => void resolveEntity("series", work.series ?? "") : undefined);
  const voiceOpen = (name: string) => {
    const nameKey = name.trim().toLocaleLowerCase();
    const credit = work.voiceCredits?.find((item) => item.displayName.trim().toLocaleLowerCase() === nameKey);
    const creditPath = voiceDetailPath(credit?.routeKey);
    if (creditPath) {
      openEntityRoute(creditPath);
      return;
    }
    if (onVoiceOpen) {
      onVoiceOpen(name);
      return;
    }
    void resolveEntity("voice", name);
  };
  return { circleOpen, seriesOpen, voiceOpen };
}

function entityKindLabel(kind: WorkEntityLink["kind"]) {
  switch (kind) {
    case "series":
      return i18n.t("workCard.entityKinds.series");
    case "voice":
      return i18n.t("workCard.entityKinds.voice");
    default:
      return i18n.t("workCard.entityKinds.circle");
  }
}

function openEntityRoute(route: string) {
  if (!route.startsWith("/")) return;
  const returnTo = `${window.location.pathname}${window.location.search}`;
  window.history.pushState(historyStateWithReturn(returnTo, i18n.t("workCard.back")), "", route);
  window.dispatchEvent(new Event(NAVIGATION_EVENT));
}
