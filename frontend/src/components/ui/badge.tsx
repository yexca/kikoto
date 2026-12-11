import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { Sparkles } from "lucide-react";

import { cn } from "@/lib/tailwindClassNames";

const badgeVariants = cva(
  "inline-flex items-center rounded-[var(--badge-radius)] border px-2.5 py-0.5 text-xs font-medium transition-colors",
  {
    variants: {
      variant: {
        default: "border-transparent bg-primary text-primary-foreground",
        secondary: "border-transparent bg-secondary text-secondary-foreground",
        outline: "text-foreground",
        success: "border-success-border bg-success-surface text-success-foreground",
        warning: "border-warning-border bg-warning-surface text-warning-foreground",
        info: "border-info-border bg-info-surface text-info-foreground",
        error: "border-error-border bg-error-surface text-error-foreground",
      },
    },
    defaultVariants: {
      variant: "secondary",
    },
  },
);

export interface BadgeProps extends React.HTMLAttributes<HTMLDivElement>, VariantProps<typeof badgeVariants> {}

function Badge({ className, variant, ...props }: BadgeProps) {
  return <div className={cn(badgeVariants({ variant }), className)} {...props} />;
}

/**
 * Marks text a model wrote. It says where the text came from, not a state, so it stays
 * quiet: an outline with a sparkle, in no status color.
 */
function AiMarkBadge({ className, children, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <Badge
      variant="outline"
      className={cn("shrink-0 gap-1 px-1.5 py-0 text-2xs text-muted-foreground", className)}
      {...props}
    >
      <Sparkles className="h-3 w-3" aria-hidden="true" />
      {children}
    </Badge>
  );
}

export { AiMarkBadge, Badge, badgeVariants };
