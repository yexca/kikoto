import { AlertTriangle, ArrowRight, ChevronRight, CircleAlert, CloudDownload, EyeOff, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { formatDateTime } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import type { LibrarySource, MetadataIssueWork } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import { compactActionClassName as issueActionClassName, isNotFoundIssue } from "./WorkMaintenanceStatus";

type MetadataIssueActionProps = {
  disabled: boolean;
  /** Enabled remote sources that provide metadata; each can be asked instead of DLsite. */
  remoteSources?: LibrarySource[];
  /** Retries from DLsite, or from the given remote source. */
  onRetry: (ids: number[], sourceId?: number) => void;
  /** Dismisses an edition's not-found outcomes; absent without permission. */
  onDismiss?: (ids: number[]) => void;
  /** Opens the DLsite proxy settings beside a failed DLsite update; absent without permission. */
  onOpenProxySettings?: () => void;
};

type MetadataIssue = MetadataIssueWork["issues"][number];

function issueLabelKey(issue: MetadataIssue) {
  if (issue.status === "unavailable")
    return issue.component === "cover" ? "metadataIssues.coverUnavailable" : "metadataIssues.unavailable";
  return issue.component === "cover" ? "metadataIssues.coverFailed" : "metadataIssues.metadataFailed";
}

/**
 * A table row's affected editions and providers, folded until asked for. Each
 * entry names its edition, what failed, and the recovery it offers.
 */
export function MetadataIssueDetails({ items, ...actions }: MetadataIssueActionProps & { items: MetadataIssueWork[] }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  return (
    <details className="group mt-1.5 text-xs">
      <summary className="-ml-0.5 inline-flex min-h-11 cursor-pointer list-none items-center gap-1 rounded-sm text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:min-h-6 [&::-webkit-details-marker]:hidden">
        <ChevronRight className="h-3.5 w-3.5 transition-transform group-open:rotate-90" aria-hidden="true" />
        {t("workMaintenance.details", { count: items.length })}
      </summary>
      <ul className="mt-1 max-w-2xl divide-y overflow-hidden rounded-md border bg-background/50">
        {items.map((item) => (
          <li
            key={`${item.workId}:${item.providerCode}`}
            className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 px-3 py-2"
          >
            <div className="min-w-0 space-y-1">
              <p className="break-words font-medium">
                <span className="font-mono">{item.primaryCode}</span>
                <span className="text-muted-foreground"> · {item.providerName}</span>
              </p>
              {item.issues.map((issue) => (
                <p key={issue.component} className="flex flex-wrap items-center gap-x-1.5 text-muted-foreground">
                  <span
                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                      issue.status !== "unavailable" ? "bg-warning" : "bg-error"
                    }`}
                    aria-hidden="true"
                  />
                  <span className="text-foreground">{t(issueLabelKey(issue))}</span>
                  <span aria-hidden="true">·</span>
                  <span>{t("metadataIssues.attempts", { count: issue.failureCount })}</span>
                  <span aria-hidden="true">·</span>
                  <time dateTime={issue.checkedAt}>
                    {formatDateTime(issue.checkedAt, resolvedLocale) || issue.checkedAt}
                  </time>
                </p>
              ))}
            </div>
            <MetadataIssueActions item={item} {...actions} />
          </li>
        ))}
      </ul>
    </details>
  );
}

/**
 * The work inspector's metadata state while something failed: each issue says
 * what failed in place of a state, with its recovery below. It names an
 * edition only where the inspected work's own code does not already say which.
 */
export function MetadataIssueList({
  items,
  workCode,
  ...actions
}: MetadataIssueActionProps & { items: MetadataIssueWork[]; workCode: string }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const namesEditions = items.length > 1 || items.some((item) => item.primaryCode !== workCode);
  return (
    <ul className="min-w-0 divide-y">
      {items.map((item) => (
        <li key={`${item.workId}:${item.providerCode}`} className="space-y-2 py-3 first:pt-0 last:pb-0">
          {item.issues.map((issue) => {
            const Icon = issue.status === "unavailable" ? CircleAlert : AlertTriangle;
            return (
              <div key={issue.component} className="flex min-w-0 gap-1.5">
                <Icon
                  className={`mt-[3px] h-3.5 w-3.5 shrink-0 ${
                    issue.status === "unavailable" ? "text-error" : "text-warning"
                  }`}
                  aria-hidden="true"
                />
                <div className="min-w-0 flex-1 text-xs leading-5 text-muted-foreground">
                  <p className="break-words text-sm leading-5 text-foreground">{t(issueLabelKey(issue))}</p>
                  {namesEditions && (
                    <p className="break-words">
                      <span className="font-mono">{item.primaryCode}</span> · {item.providerName}
                    </p>
                  )}
                  <p className="break-words">
                    {!namesEditions && `${item.providerName} · `}
                    {t("metadataIssues.attempts", { count: issue.failureCount })}
                  </p>
                  <time className="block" dateTime={issue.checkedAt}>
                    {formatDateTime(issue.checkedAt, resolvedLocale) || issue.checkedAt}
                  </time>
                </div>
              </div>
            );
          })}
          {item.retrying ? (
            <p role="status" className="flex items-center gap-1.5 text-xs leading-5 text-primary">
              <RefreshCw className="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
              {t("metadataIssues.retrying")}
            </p>
          ) : (
            <MetadataIssueActions item={item} {...actions} />
          )}
        </li>
      ))}
    </ul>
  );
}

/**
 * One edition's recovery. The entry already names the edition, so the buttons
 * show only the action and carry the code in their accessible names; a long
 * source name is cut inside its button instead of widening the entry.
 */
function MetadataIssueActions({
  item,
  disabled,
  remoteSources = [],
  onRetry,
  onDismiss,
  onOpenProxySettings,
}: MetadataIssueActionProps & { item: MetadataIssueWork }) {
  const { t } = useTranslation();
  const fromDLsite = item.providerCode === "dlsite";
  const dismissible = onDismiss !== undefined && isNotFoundIssue(item);
  const failedDLsite = fromDLsite && item.issues.some((issue) => issue.status !== "unavailable");
  const code = item.primaryCode;
  const blocked = disabled || item.retrying;
  if (!fromDLsite && !dismissible) return null;
  return (
    <div className="flex min-w-0 max-w-full flex-wrap gap-1.5 max-sm:gap-2.5">
      {fromDLsite && (
        <Button
          size="sm"
          variant="outline"
          className={issueActionClassName}
          disabled={blocked}
          aria-label={t("workMaintenance.retryEdition", { code })}
          onClick={() => onRetry([item.workId])}
        >
          <RefreshCw className="h-3.5 w-3.5" />
          {t("workMaintenance.retryAction")}
        </Button>
      )}
      {dismissible && (
        <Button
          size="sm"
          variant="outline"
          className={issueActionClassName}
          disabled={blocked}
          aria-label={t("workMaintenance.dismissEdition", { code })}
          title={t("workMaintenance.dismissHint")}
          onClick={() => onDismiss([item.workId])}
        >
          <EyeOff className="h-3.5 w-3.5" />
          {t("workMaintenance.dismissAction")}
        </Button>
      )}
      {onOpenProxySettings && failedDLsite && (
        <Button
          size="sm"
          variant="ghost"
          className={cn(issueActionClassName, "text-muted-foreground")}
          onClick={onOpenProxySettings}
        >
          {t("workMaintenance.proxySettings")}
          <ArrowRight className="h-3.5 w-3.5" />
        </Button>
      )}
      {fromDLsite &&
        remoteSources.map((source) => (
          <Button
            key={source.id}
            size="sm"
            variant="outline"
            className={cn(issueActionClassName, "min-w-0 max-w-full")}
            disabled={blocked}
            aria-label={t("workMaintenance.fetchEditionFrom", { code, source: source.displayName })}
            title={t("workMaintenance.fetchFrom", { source: source.displayName })}
            onClick={() => onRetry([item.workId], source.id)}
          >
            <CloudDownload className="h-3.5 w-3.5 shrink-0" />
            <span className="truncate">{t("workMaintenance.fetchFrom", { source: source.displayName })}</span>
          </Button>
        ))}
    </div>
  );
}
