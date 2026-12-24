import type { TFunction } from "i18next";
import { Headphones, Info, Trash2 } from "lucide-react";

import type { ActionMenuItem } from "@/components/ui/action-menu";

/**
 * The actions of a Record item's More menu, on a tile, a row, or an open
 * viewer: Details, and Delete when `onDelete` is given, for a viewer who may
 * delete files. `onListen` leads with Play as audio, for a video that has no
 * button of its own for it.
 */
export function recordItemActions(
  t: TFunction,
  onInfo: () => void,
  onDelete?: () => void,
  onListen?: () => void,
): ActionMenuItem[] {
  const items: ActionMenuItem[] = [
    { key: "info", label: t("records.info.action"), icon: <Info className="h-4 w-4" />, onSelect: onInfo },
  ];
  if (onListen) {
    items.unshift({
      key: "listen",
      label: t("records.player.listen"),
      icon: <Headphones className="h-4 w-4" />,
      onSelect: onListen,
    });
  }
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
