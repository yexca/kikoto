import { FolderSearch, FolderTree, Loader2, RotateCcw, Square } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogHeader } from "@/components/ui/dialog";
import { Switch } from "@/components/ui/switch";
import { toastFromError, useToast } from "@/components/ui/toast";
import { useStableCallback } from "@/hooks/useStableCallback";
import { formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import {
  api,
  ApiError,
  type OpenListIndexRun,
  type OpenListIndexRunRequest,
  type OpenListIndexState,
  type OpenListIndexSummary,
} from "@/lib/api";
import { createEffectScope, type EffectScope, startLoad } from "@/lib/effectScope";

import { OpenListCardsSection, openListCardFillControls } from "./OpenListCards";
import { OpenListIndexDirDetails } from "./OpenListIndexDirDetails";
import {
  mergeOpenListIndexListing,
  OPENLIST_INDEX_RUN_ACTIVE,
  openListIndexActive,
  openListIndexCanContinue,
  openListIndexContinueLabel,
  openListIndexRunProgress,
  openListIndexSummaryOf,
  type OpenListIndexTreeNode,
} from "./openListIndexModel";
import { OpenListIndexSummaryLine } from "./OpenListIndexStatus";
import { OpenListIndexTree } from "./OpenListIndexTree";
import { useOpenListIndexPoll } from "./useOpenListIndexPoll";

/**
 * An OpenList source's index as a folder tree: the source's state and runs
 * on top, the folders below, and the selected folder's details and works
 * beside them, with the source's work cards under its state. While a run is
 * active the state and the open folders are read again every couple of
 * seconds; while a card fill is, the state and the selected folder's cards
 * are. A failed read keeps what is shown.
 */
export function OpenListIndexPanel({
  source,
  readOnly,
  onSummary,
  onClose,
}: {
  source: { id: number; displayName: string; enabled?: boolean };
  /** Demo shows the index; nothing runs. */
  readOnly: boolean;
  /** Receives each state the panel reads or a run returns. */
  onSummary?: (summary: OpenListIndexSummary) => void;
  /** `changed` is true when a run was started or stopped from the panel. */
  onClose: (changed: boolean) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const sourceId = source.id;
  const [state, setState] = useState<OpenListIndexState | null>(null);
  const [stateFailed, setStateFailed] = useState(false);
  const [stateAttempt, setStateAttempt] = useState(0);
  const [nodes, setNodes] = useState<Record<string, OpenListIndexTreeNode>>({});
  const [rootPath, setRootPath] = useState<string | null>(null);
  const [rootMissing, setRootMissing] = useState(false);
  const [rootFailed, setRootFailed] = useState(false);
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const [selected, setSelected] = useState<string | null>(null);
  const [problemsOnly, setProblemsOnly] = useState(false);
  const [revision, setRevision] = useState(0);
  // Changes whenever the cards may have changed, so the selected folder's are read again.
  const [cardsRevision, setCardsRevision] = useState(0);
  const [starting, setStarting] = useState<OpenListIndexRunRequest | null>(null);
  const [stopping, setStopping] = useState(false);
  const changed = useRef(false);
  const rootOpened = useRef(false);
  // The newest read of each folder; an older one that lands later is dropped.
  const newestRead = useRef(new Map<string, number>());
  // Reads the panel starts outside an effect end with it.
  const lifetime = useRef<EffectScope | null>(null);
  const detailsRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const scope = createEffectScope();
    lifetime.current = scope;
    return () => scope.cancel();
  }, []);

  const reportSummary = useStableCallback((next: OpenListIndexState) => onSummary?.(openListIndexSummaryOf(next)));
  const applyState = useCallback(
    (next: OpenListIndexState) => {
      setState(next);
      setStateFailed(false);
      reportSummary(next);
    },
    [reportSummary],
  );

  /** Reads a folder and its subfolders; the root when `path` is omitted. */
  const loadDir = useStableCallback((path?: string) => {
    const scope = lifetime.current;
    if (!scope) return Promise.resolve();
    const readKey = path ?? "<root>";
    const read = (newestRead.current.get(readKey) ?? 0) + 1;
    newestRead.current.set(readKey, read);
    const newest = () => newestRead.current.get(readKey) === read;
    if (path !== undefined)
      setNodes((current) =>
        current[path] ? { ...current, [path]: { ...current[path], loading: true, failed: false } } : current,
      );
    return scope.load((signal) => api.getOpenListIndexDir(sourceId, path, signal), {
      onSuccess: (listing) => {
        if (!newest()) return;
        setNodes((current) => mergeOpenListIndexListing(current, listing));
        if (path !== undefined) return;
        setRootPath(listing.dir.path);
        // The root opens with the panel; after that it opens and closes like any folder.
        if (!rootOpened.current) {
          rootOpened.current = true;
          setExpanded((current) => new Set(current).add(listing.dir.path));
        }
        setRootMissing(false);
        setRootFailed(false);
        setSelected((current) => current ?? listing.dir.path);
      },
      onError: (error) => {
        if (!newest()) return;
        const missing = error instanceof ApiError && error.status === 404;
        if (path === undefined) {
          if (missing) setRootMissing(true);
          else setRootFailed(true);
          return;
        }
        if (missing) {
          // The folder left the index, such as when a refresh of its parent found it gone.
          setExpanded((current) => {
            const next = new Set(current);
            next.delete(path);
            return next;
          });
          setSelected((current) => (current === path ? null : current));
        }
        setNodes((current) =>
          current[path] ? { ...current, [path]: { ...current[path], loading: false, failed: !missing } } : current,
        );
      },
    });
  });

  /** Reads the root and every open folder again. */
  const refreshTree = useStableCallback(async () => {
    await Promise.all([loadDir(), ...[...expanded].filter((path) => path !== rootPath).map((path) => loadDir(path))]);
  });

  useEffect(() => {
    return startLoad((signal) => api.getOpenListIndex(sourceId, signal), {
      onSuccess: (next) => {
        applyState(next);
        void loadDir();
      },
      onError: () => setStateFailed(true),
    });
  }, [sourceId, stateAttempt, applyState, loadDir]);

  const indexRunning = Boolean(state?.running);
  const cardsRunning = Boolean(state?.cards?.running);
  useOpenListIndexPoll(sourceId, state ? openListIndexActive(state) : false, (next) => {
    applyState(next);
    if (indexRunning || next.running) {
      void refreshTree();
      if (!next.running) setRevision((value) => value + 1);
    }
    if (cardsRunning || next.cards?.running) setCardsRevision((value) => value + 1);
  });

  /** A card fill started or stopped here. */
  const applyCardsState = (next: OpenListIndexState) => {
    applyState(next);
    changed.current = true;
    setCardsRevision((value) => value + 1);
  };

  const toggle = (path: string) => {
    const opening = !expanded.has(path);
    setExpanded((current) => {
      const next = new Set(current);
      if (opening) next.add(path);
      else next.delete(path);
      return next;
    });
    if (opening && nodes[path]?.children === null) void loadDir(path);
  };

  const select = (path: string) => {
    setSelected(path);
    // A phone stacks the details under the tree, so bring them into view.
    if (!window.matchMedia("(min-width: 1024px)").matches) {
      window.requestAnimationFrame(() => detailsRef.current?.scrollIntoView({ block: "start", behavior: "smooth" }));
    }
  };

  const run = async (request: OpenListIndexRunRequest) => {
    if (readOnly) return;
    setStarting(request);
    try {
      applyState(await api.startOpenListIndexRun(sourceId, request));
      changed.current = true;
      void refreshTree();
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.runFailed")));
      // Another run started meanwhile: show it.
      if (error instanceof ApiError && error.code === OPENLIST_INDEX_RUN_ACTIVE) setStateAttempt((value) => value + 1);
    } finally {
      setStarting(null);
    }
  };

  const stop = async () => {
    if (readOnly) return;
    setStopping(true);
    try {
      applyState(await api.stopOpenListIndexRun(sourceId));
      changed.current = true;
      setRevision((value) => value + 1);
      void refreshTree();
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.stopFailed")));
    } finally {
      setStopping(false);
    }
  };

  const close = () => onClose(changed.current);
  const running = Boolean(state?.running);
  const runDisabled = readOnly || running || starting !== null || source.enabled === false;
  const selectedNode = selected ? nodes[selected] : undefined;

  return (
    <Dialog onClose={close} size="2xl" className="lg:h-[min(88dvh,var(--dialog-max-height))]">
      <DialogHeader
        icon={<FolderTree className="h-5 w-5" />}
        title={t("openListIndex.panelTitle")}
        description={source.displayName}
        onClose={close}
        closeLabel={t("common.close")}
      />
      <DialogBody className="grid min-h-0 content-start gap-5 lg:grid-rows-[auto_minmax(0,1fr)] lg:content-stretch lg:overflow-hidden">
        {state === null ? (
          stateFailed ? (
            <div
              role="alert"
              className="flex flex-wrap items-center justify-between gap-3 text-sm text-error-foreground"
            >
              <span>{t("openListIndex.loadFailed")}</span>
              <Button variant="outline" size="sm" onClick={() => setStateAttempt((value) => value + 1)}>
                {t("common.retry")}
              </Button>
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">{t("common.loading")}</p>
          )
        ) : (
          <>
            <IndexOverview
              state={state}
              readOnly={readOnly}
              enabled={source.enabled !== false}
              starting={starting}
              stopping={stopping}
              onRun={(request) => void run(request)}
              onStop={() => void stop()}
              onCardsState={applyCardsState}
            />
            <div className="grid min-h-0 gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,24rem)]">
              <section className="grid min-h-0 min-w-0 content-start gap-2 lg:grid-rows-[auto_minmax(0,1fr)]">
                <div className="flex min-w-0 items-center justify-between gap-3 border-b pb-2">
                  <h4 className="text-sm font-semibold">{t("openListIndex.folders")}</h4>
                  <label className="flex items-center gap-2 text-xs text-muted-foreground">
                    {t("openListIndex.problemsOnly")}
                    <Switch
                      checked={problemsOnly}
                      onCheckedChange={setProblemsOnly}
                      aria-label={t("openListIndex.problemsOnly")}
                    />
                  </label>
                </div>
                <div className="app-scrollbar min-h-0 min-w-0 lg:overflow-y-auto">
                  {rootPath && nodes[rootPath] ? (
                    <OpenListIndexTree
                      rootPath={rootPath}
                      nodes={nodes}
                      expanded={expanded}
                      selected={selected}
                      problemsOnly={problemsOnly}
                      onToggle={toggle}
                      onSelect={select}
                    />
                  ) : rootMissing ? (
                    <p className="py-3 text-sm text-muted-foreground">{t("openListIndex.rootNotListed")}</p>
                  ) : rootFailed ? (
                    <div
                      role="alert"
                      className="flex flex-wrap items-center justify-between gap-3 py-3 text-sm text-error-foreground"
                    >
                      <span>{t("openListIndex.foldersLoadFailed")}</span>
                      <Button variant="outline" size="sm" onClick={() => void loadDir()}>
                        {t("common.retry")}
                      </Button>
                    </div>
                  ) : (
                    <p className="py-3 text-sm text-muted-foreground">{t("common.loading")}</p>
                  )}
                  {problemsOnly &&
                    rootPath &&
                    nodes[rootPath] &&
                    nodes[rootPath].dir.subtree.pending + nodes[rootPath].dir.subtree.failed === 0 && (
                      <p className="py-2 text-sm text-muted-foreground">{t("openListIndex.noProblems")}</p>
                    )}
                </div>
              </section>
              <div
                ref={detailsRef}
                className="app-scrollbar min-h-0 min-w-0 scroll-mt-4 lg:overflow-y-auto lg:border-l lg:pl-5"
              >
                {selectedNode ? (
                  <OpenListIndexDirDetails
                    sourceId={sourceId}
                    dir={selectedNode.dir}
                    revision={revision}
                    actionsDisabled={runDisabled}
                    starting={starting}
                    cacheNote={state.refreshBypassesServerCache === false}
                    onRun={(request) => void run(request)}
                    cards={{
                      revision: cardsRevision,
                      canFill: !readOnly && !cardsRunning,
                      secondsPerRequest: state.cards?.secondsPerRequest ?? 1,
                      onState: applyCardsState,
                    }}
                  />
                ) : rootPath ? (
                  <p className="text-sm text-muted-foreground">{t("openListIndex.selectFolder")}</p>
                ) : null}
              </div>
            </div>
          </>
        )}
      </DialogBody>
    </Dialog>
  );
}

/**
 * The source's index state, the run in progress or why the last one stopped,
 * the source-wide runs, and the source's work cards.
 */
function IndexOverview({
  state,
  readOnly,
  enabled,
  starting,
  stopping,
  onRun,
  onStop,
  onCardsState,
}: {
  state: OpenListIndexState;
  readOnly: boolean;
  enabled: boolean;
  starting: OpenListIndexRunRequest | null;
  stopping: boolean;
  onRun: (request: OpenListIndexRunRequest) => void;
  onStop: () => void;
  onCardsState: (state: OpenListIndexState) => void;
}) {
  const { t } = useTranslation();
  const canContinue = openListIndexCanContinue(state);
  const runDisabled = readOnly || state.running || starting !== null || !enabled;
  return (
    <section className="grid min-w-0 gap-3" aria-label={t("openListIndex.overview")}>
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1 text-sm">
          <OpenListIndexSummaryLine summary={state} className="block" />
          <p className="text-xs text-muted-foreground">
            <span className="font-mono">{state.rootPath}</span>
            {" · "}
            {t("openListIndex.scanDepth", { count: state.scanDepth })}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {state.running ? (
            <Button variant="outline" size="sm" disabled={readOnly || stopping} onClick={onStop}>
              {stopping ? <Loader2 className="h-4 w-4 animate-spin" /> : <Square className="h-4 w-4" />}
              {t("openListIndex.stop")}
            </Button>
          ) : (
            canContinue && (
              <Button size="sm" disabled={runDisabled} onClick={() => onRun({ action: "continue" })}>
                {starting?.action === "continue" && !("path" in starting && starting.path) ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <FolderSearch className="h-4 w-4" />
                )}
                {t(`openListIndex.${openListIndexContinueLabel(state)}`)}
              </Button>
            )
          )}
          {state.status !== "none" && (
            <Button variant="ghost" size="sm" disabled={runDisabled} onClick={() => onRun({ action: "rebuild" })}>
              {starting?.action === "rebuild" ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <RotateCcw className="h-4 w-4" />
              )}
              {t("openListIndex.rebuild")}
            </Button>
          )}
        </div>
      </div>
      {state.run && <RunProgress run={state.run} rootPath={state.rootPath} />}
      {!enabled && <p className="text-xs text-muted-foreground">{t("openListIndex.sourceDisabled")}</p>}
      {state.cards && state.cards.codes > 0 && (
        <OpenListCardsSection
          controls={openListCardFillControls(state.sourceId, onCardsState)}
          cards={state.cards}
          readOnly={readOnly}
        />
      )}
    </section>
  );
}

function RunProgress({ run, rootPath }: { run: OpenListIndexRun; rootPath: string }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const progress = openListIndexRunProgress(run);
  const scope = run.path === rootPath || run.path === "" ? "all" : "path";
  const label =
    run.kind === "root"
      ? t("openListIndex.runKinds.root")
      : run.kind === "rebuild"
        ? t("openListIndex.runKinds.rebuild")
        : run.kind === "continue"
          ? t(`openListIndex.runKinds.continue_${scope}`, { path: run.path })
          : t(run.recursive ? "openListIndex.runKinds.refreshSubtree" : "openListIndex.runKinds.refresh", {
              path: run.path,
            });
  const number = (value: number) => formatNumber(value, resolvedLocale);
  return (
    <div className="grid min-w-0 gap-1.5 rounded-md border border-info-border bg-info-surface px-3 py-2 text-xs text-info-foreground">
      <div className="flex min-w-0 items-center gap-2">
        <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
        <span className="min-w-0 truncate font-medium" title={label}>
          {label}
        </span>
      </div>
      <div
        className="h-1.5 overflow-hidden rounded-full bg-background/60"
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={progress === null ? undefined : Math.round(progress * 100)}
      >
        <div
          className="h-full rounded-full bg-info transition-[width] duration-300 motion-reduce:transition-none"
          style={{ width: `${Math.round((progress ?? 0) * 100)}%` }}
        />
      </div>
      <p className="tabular-nums">
        {t("openListIndex.runCounts", {
          listed: number(run.dirsListed),
          pending: number(run.dirsPending),
          failed: number(run.dirsFailed),
          works: number(run.worksFound),
        })}
      </p>
    </div>
  );
}
