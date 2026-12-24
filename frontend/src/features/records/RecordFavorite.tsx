import { Heart } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/tailwindClassNames";

/** The filled heart a favorite carries: before its name, or with `className` over a photo tile that has none. */
export function FavoriteMark({ className }: { className?: string }) {
  const { t } = useTranslation();
  const label = t("records.favorite.marked");
  return (
    <>
      <span role="img" aria-label={label} title={label} className={cn("text-primary", className)}>
        <Heart className="inline-block h-3.5 w-3.5 fill-current align-[-0.125em]" aria-hidden="true" />
      </span>{" "}
    </>
  );
}

/** Marks or unmarks the file an open viewer shows. */
export function RecordFavoriteButton({ favorite, onToggle }: { favorite: boolean; onToggle: () => void }) {
  const { t } = useTranslation();
  const label = t(favorite ? "records.favorite.remove" : "records.favorite.add");
  return (
    <Button
      variant="ghost"
      size="icon"
      className="h-11 w-11"
      aria-label={label}
      aria-pressed={favorite}
      title={label}
      onClick={onToggle}
    >
      <Heart className={cn("h-5 w-5", favorite && "fill-current text-primary")} />
    </Button>
  );
}
