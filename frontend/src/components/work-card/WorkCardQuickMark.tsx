import { BookmarkPlus, CheckCircle2, Circle, Headphones, PauseCircle, Repeat2 } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import type { ListeningStatus } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { isMobileViewport } from "./mobileViewport";
import { WorkCardActionButton } from "./WorkCardActions";

export function WorkCardQuickMarkButton({
  value,
  disabled,
  showLabel = false,
  responsiveLabel = false,
  canOpen,
  onChange,
}: {
  value: ListeningStatus;
  disabled?: boolean;
  showLabel?: boolean;
  responsiveLabel?: boolean;
  /** Runs before the menu opens; false keeps it closed, for example when a mark is not permitted. */
  canOpen?: () => boolean;
  onChange: (status: ListeningStatus) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement | null>(null);
  const current = quickMarkMeta(value);
  const currentLabel = t(listeningStatusKey(value));
  const bottomCollisionPadding = isMobileViewport() ? 168 : 12;

  return (
    <div className="relative" ref={ref}>
      <WorkCardActionButton
        title={t("workCard.mark", { status: currentLabel })}
        disabled={disabled}
        showLabel={showLabel}
        responsiveLabel={responsiveLabel}
        label={currentLabel}
        popup="menu"
        expanded={open}
        onClick={(event) => {
          event.stopPropagation();
          if (!open && canOpen && !canOpen()) return;
          setOpen((value) => !value);
        }}
      >
        <current.icon className={`h-4 w-4 ${current.active ? current.className : "text-muted-foreground"}`} />
      </WorkCardActionButton>
      <AnchoredPopover
        open={open}
        anchorRef={ref}
        onOpenChange={setOpen}
        bottomCollisionPadding={bottomCollisionPadding}
        ariaLabel={t("workCard.mark", { status: currentLabel })}
        className="w-40 p-1 text-sm"
      >
        {quickMarkOptions.map((option) => {
          const meta = quickMarkMeta(option);
          const selected = option === value;
          return (
            <button
              key={option}
              className={cn(
                "flex min-h-11 w-full items-center gap-2 rounded-md px-2 py-2 text-left text-sm hover:bg-muted",
                selected && "bg-primary/10 text-primary ring-1 ring-inset ring-primary/15",
              )}
              aria-pressed={selected}
              onClick={(event) => {
                event.stopPropagation();
                setOpen(false);
                onChange(option);
              }}
            >
              <meta.icon className={`h-3.5 w-3.5 ${selected && meta.active ? meta.className : ""}`} />
              <span className="min-w-0 flex-1">{t(listeningStatusKey(option))}</span>
            </button>
          );
        })}
      </AnchoredPopover>
    </div>
  );
}

const quickMarkOptions: ListeningStatus[] = ["none", "want_to_listen", "listening", "finished", "relisten", "paused"];

export function quickMarkMeta(value: ListeningStatus) {
  switch (value) {
    case "want_to_listen":
      return { icon: BookmarkPlus, active: true, className: "text-primary" };
    case "listening":
      return { icon: Headphones, active: true, className: "text-primary" };
    case "finished":
      return { icon: CheckCircle2, active: true, className: "text-success" };
    case "relisten":
      return { icon: Repeat2, active: true, className: "text-primary" };
    case "paused":
      return { icon: PauseCircle, active: true, className: "text-warning" };
    default:
      return { icon: Circle, active: false, className: "" };
  }
}

function listeningStatusKey(value: ListeningStatus) {
  return `workCard.status.${value}` as const;
}
