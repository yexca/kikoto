import { ExternalLink } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/tailwindClassNames";

export function WorkCardFooter({
  left,
  right,
  className,
}: {
  left?: ReactNode;
  right?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "mt-auto flex h-11 shrink-0 items-center justify-between gap-1 border-t border-border/70 px-1.5",
        className,
      )}
    >
      <div className="flex min-w-0 items-center gap-1">{left}</div>
      {/* The right group takes the free space so an action can tell whether its label fits. */}
      <div className="flex min-w-0 grow items-center justify-end gap-1">{right}</div>
    </div>
  );
}

/** A labeled action that keeps the borderless look of the icon actions in a card footer. */
export const quietLabelButtonClassName = "h-8 gap-1.5 px-2";

export function WorkCardActionButton({
  title,
  disabled,
  showLabel = false,
  responsiveLabel = false,
  quiet = false,
  label,
  labelClassName,
  popup,
  expanded,
  children,
  onClick,
}: {
  title: string;
  disabled?: boolean;
  /** The kind of popup the button opens; pass it with `expanded`. */
  popup?: "dialog" | "menu";
  expanded?: boolean;
  showLabel?: boolean;
  responsiveLabel?: boolean;
  /** Shows the label without the outline, beside the icon actions of a card footer. */
  quiet?: boolean;
  label?: ReactNode;
  labelClassName?: string;
  children: ReactNode;
  onClick: (event: React.MouseEvent<HTMLButtonElement>) => void;
}) {
  return (
    <Button
      variant={showLabel && !quiet ? "outline" : "ghost"}
      size={showLabel ? "sm" : "icon"}
      className={
        showLabel
          ? quiet
            ? quietLabelButtonClassName
            : responsiveLabel
              ? "h-8 w-8 px-0 sm:w-auto sm:px-3"
              : "h-8"
          : "h-8 w-8"
      }
      title={title}
      aria-label={title}
      aria-haspopup={popup}
      aria-expanded={popup ? expanded : undefined}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
      {showLabel && <span className={cn(responsiveLabel && "hidden sm:inline", labelClassName)}>{label ?? title}</span>}
    </Button>
  );
}

/** Opens a work on DLsite; a work without a DLsite page, such as a custom work, shows none. */
export function WorkCardDLsiteAction({ href }: { href: string }) {
  const { t } = useTranslation();
  if (!href) return null;
  return (
    <Button variant="ghost" size="icon" className="h-8 w-8" asChild title={t("workCard.openDLsite")}>
      <a
        href={href}
        target="_blank"
        rel="noreferrer"
        onClick={(event) => event.stopPropagation()}
        aria-label={t("workCard.openDLsite")}
      >
        <ExternalLink className="h-4 w-4" />
      </a>
    </Button>
  );
}
