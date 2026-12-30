import type { PointerEvent, ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { openLinkInPlace } from "@/lib/linkNavigation";
import { isNativeApp } from "@/lib/serverConfig";
import { cn } from "@/lib/tailwindClassNames";

import type { WorkCardShellProps, WorkCardViewModel } from "./workCardModel";

/** The address a card opens and its in-app navigation. */
export type WorkCardLink = { href: string; open: () => void };

/**
 * The card's link, or null for a card that is none: one that cannot open, one
 * in selection mode, and one that opens something without an address.
 */
export function workCardLink({
  href,
  selection,
  canOpen = true,
  onOpen,
}: Pick<WorkCardShellProps, "href" | "selection" | "canOpen" | "onOpen">): WorkCardLink | null {
  return href && onOpen && canOpen && !selection ? { href, open: onOpen } : null;
}

/**
 * The part of a card that opens its work. With a link, the title holds it and
 * it covers this area (`.work-card-open` in `styles.css`), so the browser
 * offers a new tab anywhere on it; the area's own buttons lie above the link
 * instead of inside it. Without one, the area itself is the button.
 */
export function WorkCardOpenArea({
  link,
  canOpen = true,
  onOpen,
  className,
  children,
}: Pick<WorkCardShellProps, "canOpen" | "onOpen"> & {
  link: WorkCardLink | null;
  className?: string;
  children: ReactNode;
}) {
  if (link) return <div className={cn("work-card-open text-left", className)}>{children}</div>;
  const press = canOpen ? onOpen : undefined;
  return (
    <div
      className={cn(
        "text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
        onOpen && (press ? "cursor-pointer" : "cursor-default"),
        className,
      )}
      role={press ? "button" : undefined}
      tabIndex={press ? 0 : undefined}
      onClick={press}
      onKeyDown={
        press
          ? (event) => {
              if (event.target !== event.currentTarget) return;
              if (event.key === "Enter" || event.key === " ") {
                event.preventDefault();
                press();
              }
            }
          : undefined
      }
    >
      {children}
    </div>
  );
}

/**
 * The card covers its marks and shortened texts with the link, which would
 * hide their tooltips. The link shows the tooltip of what lies under the
 * mouse instead.
 */
function showCoveredTooltip(event: PointerEvent<HTMLAnchorElement>) {
  if (event.pointerType !== "mouse") return;
  const link = event.currentTarget;
  const area = link.closest(".work-card-open");
  const covered = document
    .elementsFromPoint(event.clientX, event.clientY)
    .find((element) => element !== link && area?.contains(element))
    ?.closest<HTMLElement>("[title]");
  link.title = covered && covered !== link && area?.contains(covered) ? covered.title : "";
}

/** The card's title, with its link and the mark of a machine translation. */
export function WorkCardTitle({
  work,
  link,
  className,
}: {
  work: WorkCardViewModel;
  link: WorkCardLink | null;
  className: string;
}) {
  const { t } = useTranslation();
  return (
    <h3 className={cn("line-clamp-2 font-semibold", className)} title={link ? undefined : work.title}>
      {link ? (
        <a
          href={link.href}
          className="work-card-link"
          // A long press in a native shell would start dragging the link.
          draggable={isNativeApp() ? false : undefined}
          onClick={(event) => openLinkInPlace(event, link.open)}
          onPointerMove={showCoveredTooltip}
          onPointerLeave={(event) => event.currentTarget.removeAttribute("title")}
        >
          <span title={work.title}>{work.title}</span>
        </a>
      ) : (
        work.title
      )}
      {work.titleSource === "llm" && (
        <span
          className="ml-1 rounded border px-1 text-[10px] font-normal text-muted-foreground"
          title={t("workTitles.llm")}
          aria-label={t("workTitles.llm")}
        >
          {t("workTitles.llmBadge")}
        </span>
      )}
    </h3>
  );
}
