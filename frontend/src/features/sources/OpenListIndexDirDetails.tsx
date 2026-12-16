import { ChevronLeft, ChevronRight, FolderSearch, Loader2, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { formatDateTime, formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import {
  api,
  type OpenListCardCoverage,
  type OpenListIndexDir,
  type OpenListIndexRunRequest,
  type OpenListIndexState,
  type OpenListIndexWorksPage,
} from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { cn } from "@/lib/tailwindClassNames";

import { openListCardsCovered } from "./openListCardsModel";
import { OpenListCardFillButton, openListCardFillControls } from "./OpenListCards";
import {
  OPENLIST_INDEX_WORKS_PAGE_SIZE,
  openListIndexDirHasProblems,
  openListIndexDirState,
  openListIndexErrorKey,
} from "./openListIndexModel";

/**
 * The selected folder: its state and counts, the runs that act on it, the
 * cards of its subtree with a fill of only those, and the work folders it
 * holds directly. A run is offered only while nothing runs; `revision`
 * changes whenever the index may have changed, so the works are read again,
 * and `cards.revision` whenever its cards may have.
 */
export function OpenListIndexDirDetails({
  sourceId,
  dir,
  revision,
  actionsDisabled,
  starting,
  cacheNote,
  onRun,
  cards,
}: {
  sourceId: number;
  dir: OpenListIndexDir;
  revision: number;
  actionsDisabled: boolean;
  /** The run request this panel sent and is waiting on. */
  starting: OpenListIndexRunRequest | null;
  /** Shown beside the refresh actions when OpenList answers them from its own cache. */
  cacheNote: boolean;
  onRun: (request: OpenListIndexRunRequest) => void;
  cards: {
    revision: number;
    /** A fill may start: the viewer manages sources and none runs. */
    canFill: boolean;
    secondsPerRequest: number;
    onState: (state: OpenListIndexState) => void;
  };
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const state = openListIndexDirState(dir);
  const time = (value: string | null) => (value ? formatDateTime(value, resolvedLocale) : "");
  const statusLine =
    state === "running"
      ? t("openListIndex.dirStatus.running")
      : state === "listed"
        ? t("openListIndex.listedAt", { time: time(dir.listedAt) })
        : state === "failed"
          ? t("openListIndex.failedAt", {
              reason: t(`openListIndex.errorKinds.${openListIndexErrorKey(dir.errorKind)}`),
              time: time(dir.attemptedAt),
            })
          : t("openListIndex.dirStatus.pending");
  const hasSubfolders = dir.expandable || dir.dirCount > 0;
  const busy = (request: OpenListIndexRunRequest) =>
    starting !== null && JSON.stringify(starting) === JSON.stringify(request);

  const actions: Array<{ key: string; label: string; request: OpenListIndexRunRequest; icon: typeof RefreshCw }> = [
    {
      key: "refresh",
      label: t("openListIndex.refreshFolder"),
      request: { action: "refresh", path: dir.path, recursive: false },
      icon: RefreshCw,
    },
  ];
  if (hasSubfolders)
    actions.push({
      key: "refreshSubtree",
      label: t("openListIndex.refreshSubtree"),
      request: { action: "refresh", path: dir.path, recursive: true },
      icon: RefreshCw,
    });
  if (openListIndexDirHasProblems(dir))
    actions.push({
      key: "indexSubtree",
      label: t("openListIndex.indexSubtree"),
      request: { action: "continue", path: dir.path },
      icon: FolderSearch,
    });

  return (
    <section className="grid min-w-0 content-start gap-4" aria-label={dir.name}>
      <div className="min-w-0 space-y-1">
        <h4 className="truncate text-sm font-semibold" title={dir.name}>
          {dir.name}
        </h4>
        <p className="break-all font-mono text-xs text-muted-foreground">{dir.path}</p>
        <p className={cn("text-xs", state === "failed" ? "text-error-foreground" : "text-muted-foreground")}>
          {statusLine}
        </p>
      </div>
      <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-xs">
        <Fact label={t("openListIndex.facts.worksHere")} value={dir.workCount} />
        <Fact label={t("openListIndex.facts.subfolders")} value={dir.dirCount} />
        <Fact label={t("openListIndex.facts.worksBelow")} value={dir.subtree.works} />
        <Fact label={t("openListIndex.facts.notListed")} value={dir.subtree.pending} />
        <Fact label={t("openListIndex.facts.failed")} value={dir.subtree.failed} warn={dir.subtree.failed > 0} />
      </dl>
      <div className="grid gap-2">
        <div className="flex flex-wrap gap-2">
          {actions.map(({ key, label, request, icon: Icon }) => (
            <Button key={key} variant="outline" size="sm" disabled={actionsDisabled} onClick={() => onRun(request)}>
              {busy(request) ? <Loader2 className="h-4 w-4 animate-spin" /> : <Icon className="h-4 w-4" />}
              {label}
            </Button>
          ))}
        </div>
        {cacheNote && <p className="text-xs text-muted-foreground">{t("openListIndex.serverCacheNote")}</p>}
      </div>
      {/* The root's fill is the source's, offered with its cards above. */}
      <FolderCards
        key={`cards:${dir.path}`}
        sourceId={sourceId}
        path={dir.path}
        indexRevision={revision}
        {...cards}
        canFill={cards.canFill && dir.depth > 0}
      />
      <OpenListIndexWorks key={dir.path} sourceId={sourceId} path={dir.path} revision={revision} />
    </section>
  );
}

function Fact({ label, value, warn = false }: { label: string; value: number | string; warn?: boolean }) {
  const { resolvedLocale } = useLocale();
  return (
    <div className="flex min-w-0 items-baseline justify-between gap-2 border-b border-border/60 py-1">
      <dt className="truncate text-muted-foreground">{label}</dt>
      <dd className={cn("tabular-nums", warn && "text-warning-foreground")}>
        {typeof value === "number" ? formatNumber(value, resolvedLocale) : value}
      </dd>
    </div>
  );
}

/**
 * The cards of a folder's subtree, read with the folder, and a fill of the
 * codes left there. Keyed by the folder, it shows nothing until that folder's
 * numbers arrive, and drops them when a later read fails. It reads again when
 * the index or its cards may have changed.
 */
function FolderCards({
  sourceId,
  path,
  indexRevision,
  revision,
  canFill,
  secondsPerRequest,
  onState,
}: {
  sourceId: number;
  path: string;
  indexRevision: number;
  /** The cards revision. */
  revision: number;
  canFill: boolean;
  secondsPerRequest: number;
  onState: (state: OpenListIndexState) => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const [coverage, setCoverage] = useState<OpenListCardCoverage | null>(null);
  useEffect(() => {
    return startLoad((signal) => api.getOpenListIndexDir(sourceId, path, signal), {
      onSuccess: (listing) => setCoverage(listing.cards),
      onError: () => setCoverage(null),
    });
  }, [sourceId, path, indexRevision, revision]);
  if (!coverage || coverage.codes === 0) return null;
  const number = (value: number) => formatNumber(value, resolvedLocale);
  return (
    <section className="grid min-w-0 gap-2" aria-label={t("openListIndex.cards.label")}>
      <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-xs">
        <Fact
          label={t("openListIndex.cards.label")}
          value={t("openListIndex.cards.coverage", {
            covered: number(openListCardsCovered(coverage)),
            total: number(coverage.codes),
          })}
        />
        <Fact label={t("openListIndex.cards.facts.notFound")} value={coverage.notFound} />
        <Fact label={t("openListIndex.cards.facts.remaining")} value={coverage.remaining} />
      </dl>
      {canFill && coverage.remaining > 0 && (
        <div>
          <OpenListCardFillButton
            controls={openListCardFillControls(sourceId, onState)}
            count={coverage.remaining}
            secondsPerRequest={secondsPerRequest}
            path={path}
          />
        </div>
      )}
    </section>
  );
}

/** The work folders directly in a folder, a page at a time. */
function OpenListIndexWorks({ sourceId, path, revision }: { sourceId: number; path: string; revision: number }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const [page, setPage] = useState(1);
  const [result, setResult] = useState<OpenListIndexWorksPage | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    setFailed(false);
    return startLoad(
      (signal) => api.getOpenListIndexWorks(sourceId, path, page, OPENLIST_INDEX_WORKS_PAGE_SIZE, signal),
      {
        onSuccess: (next) => {
          // The folder may hold fewer works than when this page was chosen:
          // land on its last page rather than on one that no longer exists.
          const last = Math.max(1, Math.ceil(next.total / next.pageSize));
          if (page > last) setPage(last);
          else setResult(next);
        },
        onError: () => setFailed(true),
      },
    );
  }, [sourceId, path, page, revision, attempt]);

  const pages = result ? Math.max(1, Math.ceil(result.total / result.pageSize)) : 1;
  return (
    <section className="grid min-w-0 gap-2" aria-label={t("openListIndex.worksHeading")}>
      <h5 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        {t("openListIndex.worksHeading")}
        {result && result.total > 0 && <span className="ml-1.5 tabular-nums">{result.total}</span>}
      </h5>
      {failed && (
        <div role="alert" className="flex items-center justify-between gap-2 text-xs text-error-foreground">
          <span>{t("openListIndex.worksLoadFailed")}</span>
          <Button variant="outline" size="sm" onClick={() => setAttempt((value) => value + 1)}>
            {t("common.retry")}
          </Button>
        </div>
      )}
      {result === null && !failed ? (
        <p className="text-xs text-muted-foreground">{t("common.loading")}</p>
      ) : result && result.works.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t("openListIndex.noWorksHere")}</p>
      ) : result ? (
        <ul className="divide-y text-sm">
          {result.works.map((work) => (
            <li key={work.path} className="flex min-w-0 items-baseline gap-3 py-1.5">
              <span className="shrink-0 font-mono text-xs">{work.code}</span>
              <span className="min-w-0 flex-1 truncate" title={work.path}>
                {work.name}
              </span>
              {work.modifiedAt && (
                <span className="shrink-0 text-xs text-muted-foreground">
                  {formatDateTime(work.modifiedAt, resolvedLocale)}
                </span>
              )}
            </li>
          ))}
        </ul>
      ) : null}
      {result && pages > 1 && (
        <div className="flex items-center justify-end gap-1 text-xs text-muted-foreground">
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            aria-label={t("openListIndex.previousPage")}
            disabled={page <= 1}
            onClick={() => setPage((value) => value - 1)}
          >
            <ChevronLeft className="h-4 w-4" />
          </Button>
          <span className="tabular-nums">{t("openListIndex.pageOf", { page, pages })}</span>
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            aria-label={t("openListIndex.nextPage")}
            disabled={page >= pages}
            onClick={() => setPage((value) => value + 1)}
          >
            <ChevronRight className="h-4 w-4" />
          </Button>
        </div>
      )}
    </section>
  );
}
