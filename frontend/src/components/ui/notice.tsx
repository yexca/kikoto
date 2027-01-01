import { Info, type LucideIcon } from "lucide-react";
import type { HTMLAttributes, ReactNode, Ref } from "react";

import { cn } from "@/lib/tailwindClassNames";

import { statusIcons, type StatusTone } from "./statusTone";

type NoticeProps = Omit<HTMLAttributes<HTMLElement>, "title"> & {
  ref?: Ref<HTMLDivElement>;
  as?: "div" | "section";
  /** `neutral` describes the view or a state that is not a problem. */
  tone?: StatusTone | "neutral";
  /** Replaces the tone's own icon; null draws none, for content that brings its own. */
  icon?: LucideIcon | null;
  /** Turns the icon while the work it names is running. */
  spin?: boolean;
  title?: ReactNode;
  /** A quieter line under the title. */
  description?: ReactNode;
  /** Buttons beside the text, or under it where they do not fit. */
  action?: ReactNode;
  size?: "default" | "compact";
};

const neutralIcon = { Icon: Info, className: "text-muted-foreground" };

/**
 * A notice in the page or a dialog. The surface and the text stay neutral and
 * only the icon takes the status color, as in a toast. A failure that an error
 * explains uses FailureNotice, which draws this one.
 */
export function Notice({
  as: Tag = "div",
  tone = "neutral",
  icon,
  spin = false,
  title,
  description,
  action,
  size = "default",
  className,
  children,
  ...props
}: NoticeProps) {
  const status = tone === "neutral" ? neutralIcon : statusIcons[tone];
  const Icon = icon === undefined ? status.Icon : icon;
  const compact = size === "compact";
  return (
    <Tag
      className={cn(
        "flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-md border text-foreground",
        tone === "neutral" ? "bg-muted/50" : "bg-card",
        compact ? "px-2.5 py-2 text-xs" : "px-3 py-2 text-sm",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 flex-1 basis-56 items-start gap-2">
        {Icon && (
          <Icon
            className={cn(
              "shrink-0",
              compact ? "mt-px h-3.5 w-3.5" : "mt-0.5 h-4 w-4",
              status.className,
              spin && "animate-spin",
            )}
            aria-hidden="true"
          />
        )}
        <div className="min-w-0 flex-1 space-y-1 break-words [overflow-wrap:anywhere]">
          {title && <p className="font-medium">{title}</p>}
          {description && <p className="text-muted-foreground">{description}</p>}
          {children}
        </div>
      </div>
      {action && <div className="flex shrink-0 flex-wrap items-center gap-2 empty:hidden">{action}</div>}
    </Tag>
  );
}
