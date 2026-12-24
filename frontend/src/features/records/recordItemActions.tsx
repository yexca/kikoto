import type { TFunction } from "i18next";
import { Headphones, Heart, Info, Trash2 } from "lucide-react";

import type { ActionMenuItem } from "@/components/ui/action-menu";
import { cn } from "@/lib/tailwindClassNames";

/**
 * The actions of a Record item's More menu, on a tile, a row, or an open
 * viewer: Details for everyone, and each other one when its handler is given.
 * `onListen` is Play as audio, for a video that has no button of its own for
 * it, `onFavorite` marks or unmarks a favorite, and `onDelete` reviews a
 * deletion for a viewer who may delete files.
 */
export function recordItemActions(
  t: TFunction,
  {
    favorite = false,
    onListen,
    onFavorite,
    onInfo,
    onDelete,
  }: {
    favorite?: boolean;
    onListen?: () => void;
    onFavorite?: () => void;
    onInfo: () => void;
    onDelete?: () => void;
  },
): ActionMenuItem[] {
  const items: ActionMenuItem[] = [];
  if (onListen) {
    items.push({
      key: "listen",
      label: t("records.player.listen"),
      icon: <Headphones className="h-4 w-4" />,
      onSelect: onListen,
    });
  }
  if (onFavorite) {
    items.push({
      key: "favorite",
      label: t(favorite ? "records.favorite.remove" : "records.favorite.add"),
      icon: <Heart className={cn("h-4 w-4", favorite && "fill-current text-primary")} />,
      onSelect: onFavorite,
    });
  }
  items.push({ key: "info", label: t("records.info.action"), icon: <Info className="h-4 w-4" />, onSelect: onInfo });
  if (onDelete) {
    items.push({
      key: "delete",
      label: t("records.delete.action"),
      icon: <Trash2 className="h-4 w-4" />,
      destructive: true,
      onSelect: onDelete,
    });
  }
  return items;
}
