import { ListMusic, ListPlus } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { FavoriteListPicker, type FavoriteListPickerOption } from "@/components/favorite-list/FavoriteListPicker";
import { workMemberLists } from "@/components/favorite-list/favoriteListPickerModel";
import { FavoriteListPickerSurface } from "@/components/favorite-list/FavoriteListPickerSurface";
import { useWorkFavoriteLists } from "@/components/favorite-list/useWorkFavoriteLists";
import { buttonVariants } from "@/components/ui/button";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatList } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import type { WorkMemberList } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { useWorkCardLabelFit } from "./useWorkCardLabelFit";
import { WorkCardActionButton, quietLabelButtonClassName } from "./WorkCardActions";

export function WorkCardListButton({
  workId,
  active,
  disabled,
  showLabel = false,
  fitLabel = false,
  memberLists,
  ensureWorkId,
  onSaved,
}: {
  workId: number | null;
  active: boolean;
  disabled?: boolean;
  /** Names the lists beside the icon whenever the work is in one, where the row has room to spare. */
  showLabel?: boolean;
  /**
   * In a card footer: names the lists beside the icon while the footer has
   * room for the name, and shows the lit icon alone otherwise.
   */
  fitLabel?: boolean;
  /**
   * The lists holding the work, the most recent addition first, once the
   * caller has loaded them; the first names the button.
   */
  memberLists?: readonly WorkMemberList[];
  ensureWorkId?: () => Promise<number | null>;
  onSaved?: (favorite: boolean, workId: number) => void;
}) {
  const toast = useToast();
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const { demoMode, hasPermission } = useAuth();
  const mobile = useMobileNavigationLayout();
  const [open, setOpen] = useState(false);
  const [resolvedWorkId, setResolvedWorkId] = useState<number | null>(null);
  const [resolving, setResolving] = useState(false);
  const ref = useRef<HTMLDivElement | null>(null);
  const effectiveWorkId = workId ?? resolvedWorkId;
  // Demo shows the create field; the server refuses the new list as read-only.
  const canCreate = demoMode || hasPermission("favorites:write");
  const membership = useWorkFavoriteLists({ workId: effectiveWorkId, open, onSaved });
  const options = useMemo<FavoriteListPickerOption[] | null>(() => {
    const { lists, selected } = membership;
    if (!lists || !selected) return null;
    return lists.map((list) => {
      const checked = selected.has(list.id);
      return {
        list,
        state: checked ? "checked" : "unchecked",
        note: checked && list.kind === "smart" && list.matchedByRule ? t("workCard.listMatchedByRule") : undefined,
        busy: membership.isPending(list.id),
      };
    });
  }, [membership, t]);

  // Once the picker has loaded the work's lists, they name the button, so a
  // change shows before the caller reloads its own copy.
  const members: readonly WorkMemberList[] = membership.lists ? workMemberLists(membership.lists) : (memberLists ?? []);
  const firstMemberList: WorkMemberList | undefined = members[0];
  const otherMemberListCount = members.length - 1;
  const memberLabel = firstMemberList && (
    <>
      <span className="truncate">{firstMemberList.name}</span>
      {otherMemberListCount > 0 && (
        <span className="shrink-0 tabular-nums text-muted-foreground">
          {t("workCard.moreLists", { others: otherMemberListCount })}
        </span>
      )}
    </>
  );
  const sampleRef = useRef<HTMLSpanElement | null>(null);
  const fitCandidate = fitLabel && !showLabel && Boolean(firstMemberList);
  const labelFits = useWorkCardLabelFit(fitCandidate, ref, sampleRef);

  return (
    <div className="relative" ref={ref}>
      {fitCandidate && (
        <span
          ref={sampleRef}
          aria-hidden="true"
          className={cn(
            buttonVariants({ variant: "ghost", size: "sm" }),
            quietLabelButtonClassName,
            "pointer-events-none invisible absolute right-0 top-0 w-max",
          )}
        >
          <ListMusic className="h-4 w-4" />
          <span className="flex min-w-0 max-w-24 items-baseline gap-1">{memberLabel}</span>
        </span>
      )}
      <WorkCardActionButton
        title={
          firstMemberList
            ? t("workCard.inLists", {
                names: formatList(
                  members.map((list) => list.name),
                  resolvedLocale,
                ),
              })
            : active
              ? t("workCard.favoriteLists")
              : t("workCard.addToList")
        }
        disabled={disabled || resolving || (!effectiveWorkId && !ensureWorkId)}
        showLabel={(showLabel && Boolean(firstMemberList)) || labelFits}
        // Named or not, the button stays a borderless control like the mark and rating beside it.
        quiet
        popup="dialog"
        expanded={open}
        label={memberLabel || (active ? t("workCard.lists") : t("workCard.addToListShort"))}
        labelClassName={
          firstMemberList ? cn("flex min-w-0 max-w-24 items-baseline gap-1", showLabel && "sm:max-w-40") : undefined
        }
        onClick={(event) => {
          event.stopPropagation();
          if (effectiveWorkId) {
            setOpen((value) => !value);
            return;
          }
          if (!ensureWorkId) return;
          setResolving(true);
          ensureWorkId()
            .then((nextWorkId) => {
              if (!nextWorkId) return;
              setResolvedWorkId(nextWorkId);
              setOpen(true);
            })
            .catch((nextError) => toast.notify(toastFromError(nextError, t("workCard.workTrackFailed"))))
            .finally(() => setResolving(false));
        }}
      >
        {/* The plus in the icon carries "add", so the visible label stays a short noun. */}
        {active || firstMemberList ? (
          <ListMusic className={`h-4 w-4 ${active ? "fill-current text-primary" : "text-muted-foreground"}`} />
        ) : (
          <ListPlus className="h-4 w-4 text-muted-foreground" />
        )}
      </WorkCardActionButton>
      <FavoriteListPickerSurface
        open={open}
        onOpenChange={setOpen}
        anchorRef={ref}
        title={t("workCard.addToList")}
        mobile={mobile}
      >
        <FavoriteListPicker
          label={t("workCard.lists")}
          options={options}
          loadError={membership.loadError}
          onReload={membership.reload}
          canCreate={canCreate}
          autoFocusSearch={!mobile}
          disabled={disabled}
          onToggle={membership.toggle}
          onCreate={membership.create}
        />
      </FavoriteListPickerSurface>
    </div>
  );
}
