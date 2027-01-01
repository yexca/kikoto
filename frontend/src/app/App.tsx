import { USER_PREFERENCES_CHANGED } from "@/lib/recommendationSession";
import { USER_TAGS_CHANGED_EVENT } from "@/lib/userTagEvents";
import { Suspense, useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { ChevronLeft, Lock } from "lucide-react";

import { AuthProvider, useAuth } from "@/auth/AuthProvider";
import {
  INSIGHTS_PATH,
  accountListIds,
  accountShortcutIds,
  canAccessPage,
  navItems,
  navigationLabel,
  pageTurnedOff,
  visibleNavigationItems,
} from "@/app/navigation";
import type { PageID } from "@/lib/appPages";
import { Button } from "@/components/ui/button";
import { LoginPage } from "@/pages/LoginPage";
import { SetupPage } from "@/pages/SetupPage";
import { cx } from "@/lib/classNames";
import { PlayerProvider } from "@/player/PlayerProvider";
import { AppSidebar } from "@/app/AppSidebar";
import { GlobalPlayer } from "@/app/GlobalPlayer";
import type { AccountDestination } from "@/app/header/AccountPanel";
import { HeaderActions } from "@/app/HeaderActions";
import { NotFoundPage } from "@/components/NotFoundPage";
import { RouteErrorBoundary } from "@/app/RouteErrorBoundary";
import { ServerUnavailablePage } from "@/app/ServerUnavailablePage";
import {
  PageHeaderActionsSlot,
  PageHeaderDetailSlot,
  PageHeaderProvider,
  PageHeaderTitleSlot,
  usePageHeaderBackState,
} from "@/components/pageHeader";
import { SectionTitle } from "@/components/pageTitle";
import { useScrollRestoration } from "@/app/scrollRestoration";
import { MobileRuntimeProvider, useMobileRuntime } from "@/app/MobileRuntime";
import { useOfflineMode } from "@/app/useOfflineMode";
import { ConnectionBanner } from "@/app/ConnectionBanner";
import { OfflineBrowse } from "@/app/OfflineBrowse";
import { LOGIN_REQUEST_EVENT } from "@/lib/appEvents";
import { useNativeUnlockLabels } from "@/hooks/useNativePrivacySettings";
import { isNativeApp } from "@/lib/serverConfig";
import { deviceKey, localStore } from "@/lib/clientStorage";
import { currentClientStorageScope } from "@/lib/clientStorageScope";
import { currentAppPage, isWorkDetailLocationOpen, pageFromPath, type AppPage } from "@/lib/appRoutes";
import { openWorkDetail, workDetailRoute } from "@/lib/workDetailNavigation";
import type {
  ListeningEntityLinkFactory,
  ListeningHistoryWorkLinkFactory,
} from "@/features/listening-history/ListeningHistoryPage";
import { PERSONAL_DATA_PERMISSION } from "@/pages/settingsPaths";
import { preloadWorkDetail } from "@/features/work-detail/lazyWorkDetail";
import { LibraryOnboarding } from "@/features/library-setup/LibraryOnboarding";
import { LibraryMigrationGate } from "@/features/library-setup/LibraryMigrationGate";
import { useReleaseFeedUnread } from "@/features/subscriptions/useReleaseFeedUnread";
import { useLocale } from "@/i18n/LocaleProvider";
import type { UiLocale } from "@/i18n";
import {
  HISTORY_ENTRY_UPDATED_EVENT,
  NAVIGATION_EVENT,
  currentInternalLocation,
  historyScrollY,
  historyStateWithReturn,
  enableInAppBackStack,
  mobileTabResumeHistoryState,
  navigateBackOr,
  requestHistoryScrollRestoration,
  workspaceSwitchHistoryState,
} from "@/lib/browserHistory";
import { api } from "@/lib/api";
import { readLastLibraryLocation } from "@/lib/libraryBrowseState";
import { libraryTagSearchLocation } from "@/lib/libraryTagSearch";
import { voiceDetailPath } from "@/lib/voiceRoute";
import { legacyLibraryRedirect } from "@/app/legacyLibraryRoutes";
import { RemoteTrackWorkflowBridge } from "@/app/RemoteTrackWorkflowBridge";
import { useNativeBackNavigation } from "@/app/useNativeBackNavigation";
import { readMobileTabSnapshot, writeMobileTabSnapshot } from "@/lib/mobileTabState";
import {
  isWorkspaceDetailLocation,
  navigateToMobileTabHome,
  pageHomeLocation,
  scrollPageToTop,
} from "@/app/workspaceNavigation";
import { useStableCallback } from "@/hooks/useStableCallback";
import { browsePages, isCachedBrowsePage } from "@/app/browsePageChunks";
import { CachedBrowsePages } from "@/app/CachedBrowsePages";
import { RouteLoading } from "@/app/RouteLoading";
import { whenIdle } from "@/app/whenIdle";
import {
  aboutPage,
  cleanupPage,
  forYouPage,
  insightsPage,
  preloadRoutePage,
  recordsPage,
  settingsPage,
  subscriptionsPage,
  systemSettingsPage,
  tagsPage,
  translationPage,
  workflowsPage,
  workManagementPage,
} from "@/app/routePageChunks";

const SettingsPage = settingsPage.Component;
const SystemSettingsPage = systemSettingsPage.Component;
const CleanupPage = cleanupPage.Component;
const TagsPage = tagsPage.Component;
const WorkManagementPage = workManagementPage.Component;
const WorkflowsPage = workflowsPage.Component;
const TranslationPage = translationPage.Component;
const AboutPage = aboutPage.Component;
const InsightsPage = insightsPage.Component;
const ForYouPage = forYouPage.Component;
const SubscriptionsPage = subscriptionsPage.Component;
const RecordsPage = recordsPage.Component;

// Record takes the second tab while the instance offers it, making five tabs.
const preferredMobileTabs: PageID[] = ["library", "records", "favorites", "circles", "voice-actors"];
const SIDEBAR_COLLAPSED_KEY = deviceKey("kikoto:sidebar-collapsed");

enableInAppBackStack(isNativeApp());

export function App() {
  return (
    <MobileRuntimeProvider>
      <AuthProvider>
        <PageHeaderProvider>
          <LibraryMigrationGate>
            <AuthenticatedApp />
          </LibraryMigrationGate>
        </PageHeaderProvider>
      </AuthProvider>
    </MobileRuntimeProvider>
  );
}

function AuthenticatedApp() {
  useScrollRestoration();
  useNativeUnlockLabels();
  const auth = useAuth();
  const { t } = useTranslation();
  const locale = useLocale();
  const [routePage, setRoutePage] = useState<AppPage>(resolveAppPageFromLocation);
  const [workDetailOpen, setWorkDetailOpen] = useState(isWorkDetailLocationOpen);
  const [routeRenderKey, setRouteRenderKey] = useState(resolveRouteRenderKey);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => localStore.read(SIDEBAR_COLLAPSED_KEY) === "true");
  const [loginOpen, setLoginOpen] = useState(false);
  const mobileRuntime = useMobileRuntime();
  const offlineMode = useOfflineMode();
  const authState = auth.user ? "authenticated" : "anonymous";
  const clientStorageScope = currentClientStorageScope(auth.user?.id ?? null);
  const [preferenceRevision, setPreferenceRevision] = useState(0);
  useEffect(() => {
    const refresh = (event: Event) => {
      if ((event as CustomEvent<string>).detail === clientStorageScope) setPreferenceRevision((value) => value + 1);
    };
    // Renamed, merged, or deleted tags change every retained browse view that shows them.
    const refreshTags = () => setPreferenceRevision((value) => value + 1);
    window.addEventListener(USER_PREFERENCES_CHANGED, refresh);
    window.addEventListener(USER_TAGS_CHANGED_EVENT, refreshTags);
    return () => {
      window.removeEventListener(USER_PREFERENCES_CHANGED, refresh);
      window.removeEventListener(USER_TAGS_CHANGED_EVENT, refreshTags);
    };
  }, [clientStorageScope]);

  const { syncAccountPreference } = locale;
  const { hasPermission, refresh: refreshAuth } = auth;
  useEffect(() => {
    syncAccountPreference(auth.user?.id ?? null, auth.user?.uiLocale, auth.user?.demoMode ?? false);
  }, [auth.user?.demoMode, auth.user?.id, auth.user?.uiLocale, syncAccountPreference]);

  const updateLocale = useCallback(
    async (next: UiLocale) => {
      const previous = locale.preference;
      locale.setPreference(next);
      if (!auth.user || auth.demoMode) return;
      try {
        const state = await api.updateCurrentAccount({ uiLocale: next });
        if (!state.authenticated) throw new Error("Language preference could not be saved.");
        locale.setPreference(state.user.uiLocale);
        await refreshAuth();
      } catch (error) {
        locale.setPreference(previous);
        throw error;
      }
    },
    [auth.demoMode, auth.user, locale, refreshAuth],
  );
  const effectiveHasPermission = useCallback(
    (permission: string) => !auth.demoMode && hasPermission(permission),
    [auth.demoMode, hasPermission],
  );
  const navigationHasPermission = useCallback(
    (permission: string) => auth.demoMode || hasPermission(permission),
    [auth.demoMode, hasPermission],
  );
  // Demo opens every administration surface read-only even though its identity is not an administrator.
  const viewsAdministration = auth.demoMode || auth.user?.role === "admin" || auth.user?.role === "super_admin";
  const releaseFeedUnread = useReleaseFeedUnread(Boolean(auth.user) && !auth.demoMode && !offlineMode.offline);
  const listeningHistoryWorkLink = useCallback<ListeningHistoryWorkLinkFactory>(
    (primaryCode) => {
      const intent = { kind: "known" as const, canonicalCode: primaryCode };
      return {
        href: workDetailRoute(intent) ?? undefined,
        open: () => openWorkDetail(intent, { returnTo: INSIGHTS_PATH, returnLabel: t("nav.insights") }),
      };
    },
    [t],
  );
  const listeningEntityLink = useCallback<ListeningEntityLinkFactory>(
    (kind, entry) => {
      const route =
        kind === "tags"
          ? libraryTagSearchLocation("tag", entry.name, "/")
          : kind === "voices"
            ? voiceDetailPath(entry.routeKey)
            : entry.externalId
              ? `/circles/${encodeURIComponent(entry.externalId)}`
              : null;
      if (!route) return null;
      return {
        href: route,
        open: () => {
          window.history.pushState(historyStateWithReturn(INSIGHTS_PATH, t("nav.insights")), "", route);
          window.dispatchEvent(new Event(NAVIGATION_EVENT));
        },
      };
    },
    [t],
  );
  // A page the instance turned off is not found at its address.
  const availableRoutePage: AppPage = pageTurnedOff(routePage, { recordEnabled: auth.recordEnabled })
    ? "not-found"
    : routePage;
  // Work detail belongs to the page it was opened from. A detail whose owner
  // the viewer cannot open stays readable under Library.
  const page: AppPage =
    workDetailOpen &&
    availableRoutePage !== "not-found" &&
    !canAccessPage(availableRoutePage, authState, navigationHasPermission, viewsAdministration)
      ? "library"
      : availableRoutePage;
  const visibleNavItems = useMemo(
    () =>
      visibleNavigationItems({
        state: authState,
        hasPermission: navigationHasPermission,
        administrator: viewsAdministration,
        recordEnabled: auth.recordEnabled,
      }),
    [auth.recordEnabled, authState, navigationHasPermission, viewsAdministration],
  );
  // Every page the navigation offers loads its chunk while the shell is idle,
  // so opening it never waits on a loading placeholder.
  useEffect(
    () =>
      whenIdle(() => {
        for (const item of visibleNavItems) preloadRoutePage(item.id);
      }),
    [visibleNavItems],
  );
  const mobileNavItems = useMemo(() => {
    const preferred = preferredMobileTabs
      .map((id) => visibleNavItems.find((item) => item.id === id))
      .filter((item): item is NonNullable<typeof item> => Boolean(item));
    const tabCount = preferred.some((item) => item.id === "records") ? 5 : 4;
    if (preferred.length >= tabCount) return preferred.slice(0, tabCount);
    const additions = visibleNavItems.filter((item) => !preferred.some((candidate) => candidate.id === item.id));
    return [...preferred, ...additions].slice(0, tabCount);
  }, [visibleNavItems]);
  // The account panel tiles the shortcut destinations and lists Tags and
  // Settings on every layout, and lists below the sidebar breakpoint the
  // sidebar's other pages that the bottom navigation does not carry.
  const accountDestinations = useMemo<AccountDestination[]>(() => {
    const inBottomNavigation = (id: PageID) => mobileNavItems.some((item) => item.id === id);
    const everyLayoutIds: readonly string[] = [...accountShortcutIds, ...accountListIds];
    return visibleNavItems.flatMap<AccountDestination>((item) => {
      if (everyLayoutIds.includes(item.id)) {
        return [{ item, placement: inBottomNavigation(item.id) ? "wide" : "always" }];
      }
      return inBottomNavigation(item.id) ? [] : [{ item, placement: "compact" }];
    });
  }, [mobileNavItems, visibleNavItems]);
  const activeItem = useMemo(() => visibleNavItems.find((item) => item.id === page), [page, visibleNavItems]);
  const pageItem = navItems.find((item) => item.id === page);
  const pageLabel = pageItem ? navigationLabel(pageItem, t) : null;
  const canAccessCurrentPage =
    page !== "not-found" && canAccessPage(page, authState, navigationHasPermission, viewsAdministration);
  // Offline mode shows only what this device holds; the server's route pages wait for the server.
  const showRoutePage = canAccessCurrentPage && !workDetailOpen && !offlineMode.offline;

  useEffect(() => {
    const syncLocation = () => {
      setRoutePage(resolveAppPageFromLocation());
      setWorkDetailOpen(isWorkDetailLocationOpen());
      setRouteRenderKey(resolveRouteRenderKey());
    };
    window.addEventListener("popstate", syncLocation);
    window.addEventListener(NAVIGATION_EVENT, syncLocation);
    return () => {
      window.removeEventListener("popstate", syncLocation);
      window.removeEventListener(NAVIGATION_EVENT, syncLocation);
    };
  }, []);

  const rememberCurrentMobileTab = useCallback(() => {
    const currentPage = currentAppPage();
    if (currentPage === "not-found") return;
    writeMobileTabSnapshot(
      clientStorageScope,
      currentPage,
      currentInternalLocation(),
      window.history.state,
      historyScrollY(window.history.state, window.scrollY),
    );
  }, [clientStorageScope]);

  useEffect(() => {
    rememberCurrentMobileTab();
    window.addEventListener("popstate", rememberCurrentMobileTab);
    window.addEventListener(NAVIGATION_EVENT, rememberCurrentMobileTab);
    window.addEventListener(HISTORY_ENTRY_UPDATED_EVENT, rememberCurrentMobileTab);
    return () => {
      window.removeEventListener("popstate", rememberCurrentMobileTab);
      window.removeEventListener(NAVIGATION_EVENT, rememberCurrentMobileTab);
      window.removeEventListener(HISTORY_ENTRY_UPDATED_EVENT, rememberCurrentMobileTab);
    };
  }, [rememberCurrentMobileTab]);

  // Selecting the section already shown returns its list to the top; from a
  // detail inside the section it leads to that list.
  const detailShown = (id: PageID) => workDetailOpen || isWorkspaceDetailLocation(id, currentInternalLocation());

  const openPage = (id: PageID) => {
    const item = navItems.find((navItem) => navItem.id === id);
    if (!item) return;
    if (page === id && !detailShown(id)) {
      scrollPageToTop();
      return;
    }
    openPath(id === "library" ? (readLastLibraryLocation(clientStorageScope) ?? item.path) : item.path);
  };

  const openPath = (path: string, state?: unknown, restoredScrollY?: number) => {
    const nextState =
      restoredScrollY === undefined ? (state ?? {}) : requestHistoryScrollRestoration(state, restoredScrollY);
    window.history.pushState(nextState, "", path);
    window.dispatchEvent(new Event(NAVIGATION_EVENT));
    setRoutePage(resolveAppPageFromLocation());
    setWorkDetailOpen(isWorkDetailLocationOpen());
    setRouteRenderKey(resolveRouteRenderKey());
  };

  // A destination switch resumes the destination's entry together with its own
  // back stack; with an in-app back stack the switch is never a Back step.
  const openMobilePage = useStableCallback((id: PageID) => {
    const item = navItems.find((navItem) => navItem.id === id);
    if (!item) return;
    if (page === id) {
      if (detailShown(id)) navigateToMobileTabHome(id, clientStorageScope);
      else scrollPageToTop();
      return;
    }
    rememberCurrentMobileTab();
    const snapshot = readMobileTabSnapshot(clientStorageScope, id);
    if (snapshot) {
      openPath(
        snapshot.location,
        workspaceSwitchHistoryState(mobileTabResumeHistoryState(snapshot.state)),
        snapshot.scrollY,
      );
      return;
    }
    openPath(pageHomeLocation(id, clientStorageScope), workspaceSwitchHistoryState({}));
  });

  const toggleSidebar = () => {
    setSidebarCollapsed((collapsed) => {
      const next = !collapsed;
      localStore.write(SIDEBAR_COLLAPSED_KEY, String(next));
      return next;
    });
  };

  useEffect(() => {
    const openLogin = () => setLoginOpen(true);
    window.addEventListener(LOGIN_REQUEST_EVENT, openLogin);
    return () => window.removeEventListener(LOGIN_REQUEST_EVENT, openLogin);
  }, []);

  useNativeBackNavigation({ clientStorageScope, loginOpen, setLoginOpen, openPath, openMobilePage, t });

  if (auth.isLoading) {
    return (
      <div className="grid min-h-screen place-items-center bg-background text-sm text-muted-foreground">
        {t("app.loading")}
      </div>
    );
  }

  if (auth.bootstrapFailed) {
    return <ServerUnavailablePage onRetry={auth.retryBootstrap} />;
  }

  if (!auth.user && auth.setupRequired) {
    return <SetupPage />;
  }

  if (!auth.user && !auth.anonymousAccessEnabled) {
    return <LoginPage />;
  }

  return (
    <PlayerProvider key={clientStorageScope}>
      <SectionTitle name={pageLabel} />
      <RemoteTrackWorkflowBridge />
      {!offlineMode.offline && <LibraryOnboarding />}
      <div
        className={cx(
          "app-shell min-h-dvh bg-background lg:pl-[var(--app-sidebar-width)]",
          sidebarCollapsed ? "[--app-sidebar-width:4.75rem]" : "[--app-sidebar-width:13rem]",
        )}
      >
        <AppSidebar
          items={visibleNavItems}
          page={page}
          collapsed={sidebarCollapsed}
          releaseFeedUnread={releaseFeedUnread}
          onOpenPage={openPage}
          onToggleCollapsed={toggleSidebar}
        />

        <main className="app-main min-w-0">
          <header
            className="theme-shell-surface sticky top-0 z-40 border-b bg-card/95 pt-[var(--safe-area-top)] backdrop-blur lg:pt-0"
            data-toast-avoid
          >
            <div className="flex h-[var(--header-height)] min-w-0 items-center justify-between gap-2 pl-[max(0.75rem,var(--safe-area-left))] pr-[max(0.75rem,var(--safe-area-right))] max-lg:[&:has([data-fills-page-header])>:last-child]:hidden lg:h-auto lg:min-h-[var(--header-height)] lg:gap-3 lg:px-6 lg:py-2">
              <AppHeaderTitle
                title={
                  page === "not-found"
                    ? t("app.notFound")
                    : activeItem
                      ? navigationLabel(activeItem, t)
                      : t("nav.library")
                }
              />
              <div className="flex shrink-0 items-center gap-0.5 sm:gap-2">
                <PageHeaderActionsSlot className="-ml-2 flex items-center empty:hidden lg:hidden" />
                <HeaderActions
                  user={auth.user}
                  canView={navigationHasPermission}
                  accountDestinations={accountDestinations}
                  currentPage={page}
                  onLogout={() => void auth.logout()}
                  onOpenLogin={() => setLoginOpen(true)}
                  onOpenPage={openPage}
                  onOpenPath={openPath}
                  onLocaleChange={updateLocale}
                />
              </div>
            </div>
          </header>
          <ConnectionBanner offline={offlineMode.offline} manual={offlineMode.manual} />

          <RouteErrorBoundary resetKey={routeRenderKey} onOpenLibrary={() => openPath("/")}>
            <Suspense fallback={<RouteLoading />}>
              <div className="py-[var(--page-padding-y)] pl-[max(1rem,var(--safe-area-left))] pr-[max(1rem,var(--safe-area-right))] lg:px-6">
                {page !== "not-found" && !canAccessCurrentPage && (
                  <AccessRequiredPage page={page} onOpenLogin={() => setLoginOpen(true)} />
                )}
                {page === "not-found" && (
                  <NotFoundPage
                    onBack={() => navigateBackOr(() => openPath("/"))}
                    onOpenLibrary={() => openPath("/")}
                  />
                )}
                {offlineMode.offline ? (
                  <OfflineBrowse
                    activePage={canAccessCurrentPage ? page : null}
                    workDetailOpen={workDetailOpen}
                    onOpenPath={openPath}
                  />
                ) : (
                  <CachedBrowsePages
                    key={`${clientStorageScope}:${preferenceRevision}:${offlineMode.epoch}`}
                    activePage={canAccessCurrentPage ? page : null}
                    workDetailOpen={workDetailOpen}
                    storageScope={clientStorageScope}
                  />
                )}
                {/* Route pages suspend apart from the retained browse pages, which stay mounted and untouched. */}
                <Suspense fallback={<RouteLoading />}>
                  {showRoutePage && page === "settings" && auth.user && (
                    <SettingsPage
                      user={auth.user}
                      readOnly={auth.demoMode}
                      data={
                        navigationHasPermission(PERSONAL_DATA_PERMISSION)
                          ? {
                              canImportData:
                                effectiveHasPermission("favorites:write") &&
                                effectiveHasPermission("tags:write") &&
                                effectiveHasPermission("playback:use"),
                              demoMode: auth.demoMode,
                            }
                          : undefined
                      }
                      onAccountUpdated={auth.refresh}
                    />
                  )}
                  {showRoutePage && page === "system" && auth.user && (
                    <SystemSettingsPage
                      user={auth.user}
                      readOnly={auth.demoMode}
                      onAccessPolicyUpdated={auth.refreshRuntime}
                    />
                  )}
                  {showRoutePage && page === "cleanup" && auth.user && (
                    <CleanupPage
                      canManageCache={auth.demoMode || auth.hasPermission("downloads:manage")}
                      canManageDatabase={auth.demoMode || auth.hasPermission("sources:write")}
                      readOnly={auth.demoMode}
                    />
                  )}
                  {showRoutePage && page === "tags" && auth.user && (
                    <TagsPage canEdit={effectiveHasPermission("tags:write")} demoMode={auth.demoMode} />
                  )}
                  {showRoutePage && page === "metadata" && auth.user && (
                    <WorkManagementPage
                      preferenceRevision={preferenceRevision}
                      canSyncMetadata={auth.demoMode || auth.hasPermission("metadata:sync")}
                      canManageSources={auth.demoMode || auth.hasPermission("sources:write")}
                      canEditMetadata={auth.demoMode || auth.hasPermission("library:write")}
                      canCreateCustomWorks={
                        !auth.demoMode && auth.hasPermission("library:write") && auth.hasPermission("downloads:manage")
                      }
                      readOnly={auth.demoMode}
                    />
                  )}
                  {showRoutePage && page === "workflows" && (
                    <WorkflowsPage
                      canRun={auth.demoMode || auth.hasPermission("workflows:run")}
                      canSyncMetadata={auth.demoMode || auth.hasPermission("metadata:sync")}
                      readOnly={auth.demoMode}
                    />
                  )}
                  {showRoutePage && page === "translation" && auth.user && (
                    <TranslationPage
                      canTranslateMetadata={auth.hasPermission("metadata:sync") && auth.hasPermission("library:write")}
                      canTranslateFiles={auth.hasPermission("library:write")}
                      canOpenActivity={!auth.demoMode && auth.hasPermission("workflows:run")}
                      readOnly={auth.demoMode}
                    />
                  )}
                  {showRoutePage && page === "insights" && auth.user && (
                    <InsightsPage
                      listening={{
                        canClear: effectiveHasPermission("playback:use"),
                        storageScope: clientStorageScope,
                        workLink: listeningHistoryWorkLink,
                        entityLink: listeningEntityLink,
                      }}
                      demoMode={auth.demoMode}
                      onOpenPath={openPath}
                    />
                  )}
                  {showRoutePage && page === "for-you" && auth.user && (
                    <ForYouPage
                      userId={auth.user.id}
                      readOnly={auth.demoMode}
                      canMark={!auth.demoMode && effectiveHasPermission("favorites:write")}
                    />
                  )}
                  {showRoutePage && page === "subscriptions" && auth.user && (
                    <SubscriptionsPage
                      readOnly={auth.demoMode}
                      canSubscribe={effectiveHasPermission("favorites:write")}
                      canManageSchedule={effectiveHasPermission("metadata:sync")}
                      canRunWorkflows={navigationHasPermission("workflows:run")}
                      canTrackRemote={effectiveHasPermission("remote:track")}
                      canFetchRemote={effectiveHasPermission("remote:fetch") && effectiveHasPermission("metadata:sync")}
                    />
                  )}
                  {showRoutePage && page === "records" && auth.user && <RecordsPage />}
                  {showRoutePage && page === "about" && <AboutPage />}
                </Suspense>
              </div>
            </Suspense>
          </RouteErrorBoundary>
        </main>

        {!mobileRuntime.keyboardOpen && (
          <footer
            data-mobile-navigation
            className="theme-shell-surface fixed inset-x-0 bottom-0 z-30 border-t bg-card/95 pb-[var(--safe-area-bottom)] pl-[var(--safe-area-left)] pr-[var(--safe-area-right)] backdrop-blur lg:hidden"
          >
            <nav className={cx("grid", mobileNavItems.length === 5 ? "grid-cols-5" : "grid-cols-4")}>
              {mobileNavItems.map((item) => {
                const label = navigationLabel(item, t);
                return (
                  <button
                    key={item.id}
                    className={cx(
                      "group flex h-[var(--mobile-navigation-height)] items-center justify-center text-muted-foreground transition-colors",
                      page === item.id && "text-foreground",
                    )}
                    aria-label={label}
                    title={label}
                    aria-current={page === item.id ? "page" : undefined}
                    onClick={() => openMobilePage(item.id)}
                  >
                    <span
                      className={cx(
                        "relative grid h-9 w-14 place-items-center rounded-full transition-colors",
                        page === item.id ? "text-primary" : "group-active:bg-muted",
                      )}
                    >
                      {page === item.id && (
                        <span
                          aria-hidden="true"
                          data-active="true"
                          className="mobile-nav-pill absolute inset-0 rounded-full bg-primary/15"
                        />
                      )}
                      <item.icon
                        aria-hidden="true"
                        className="relative h-[1.375rem] w-[1.375rem] transition-transform duration-150 group-active:scale-90"
                      />
                    </span>
                  </button>
                );
              })}
            </nav>
          </footer>
        )}
        <GlobalPlayer keyboardOpen={mobileRuntime.keyboardOpen} offline={offlineMode.offline} />
        {loginOpen && <LoginOverlay onClose={() => setLoginOpen(false)} />}
      </div>
    </PlayerProvider>
  );
}

function AppHeaderTitle({ title }: { title: string }) {
  const back = usePageHeaderBackState();
  if (back) {
    return (
      <div className="flex min-w-0 items-center gap-1 lg:gap-2">
        <Button
          variant="ghost"
          size="icon"
          className="-ml-2 h-9 w-9 shrink-0"
          aria-label={back.label}
          title={back.label}
          onClick={back.onBack}
        >
          <ChevronLeft className="h-5 w-5" />
        </Button>
        <div className="flex min-w-0 items-baseline gap-3">
          {/* A phone keeps the detail slot's content whole and truncates the section name first. */}
          <h1 className="min-w-0 truncate text-base font-semibold lg:shrink-0 lg:text-2xl">{title}</h1>
          {back.title && (
            <p className="hidden min-w-0 truncate text-sm text-muted-foreground lg:block" title={back.title}>
              <span aria-hidden="true" className="mr-3 text-border">
                /
              </span>
              {back.title}
            </p>
          )}
        </div>
        <PageHeaderDetailSlot className="ml-1.5 flex shrink-0 items-center gap-1.5 empty:hidden lg:hidden" />
      </div>
    );
  }
  // A phone shows the Kikoto mark and the page name, followed by what the page
  // adds, such as a count; a page whose own title control names it, such as
  // the Library source menu, takes the name's place, and one that fills the
  // header, such as its open search field, takes the rest of the row. On a
  // page that draws the header's surface the name reads as the page's title,
  // set where the Library source menu's name is.
  return (
    <div className="flex min-w-0 items-center gap-1.5 max-lg:[&:has([data-fills-page-header])]:flex-1 max-lg:[&:has([data-page-header-flush])>h1]:pl-2 max-lg:[&:has([data-page-header-flush])>h1]:text-xl max-lg:[&:has([data-replaces-page-title])>h1]:hidden">
      <img src="/kikoto-icon-64.png" alt="Kikoto" className="mr-0.5 h-7 w-7 shrink-0 lg:hidden" />
      <h1 className="min-w-0 truncate text-base font-semibold lg:text-2xl">{title}</h1>
      <PageHeaderTitleSlot className="flex min-w-0 items-center gap-1.5 empty:hidden max-lg:[&:has([data-fills-page-header])]:flex-1 lg:hidden" />
    </div>
  );
}

// Fetch the current location's page chunk alongside the session request rather
// than after the shell mounts: work detail for a direct work link, otherwise
// the browse workspace the location shows.
const initialPage = pageFromPath(window.location.pathname);
if (isWorkDetailLocationOpen()) {
  preloadWorkDetail();
} else if (isCachedBrowsePage(initialPage)) {
  void browsePages[initialPage].preload().catch(() => {});
} else {
  preloadRoutePage(initialPage);
}

function LoginOverlay({ onClose }: { onClose: () => void }) {
  return (
    <div
      className="dialog-scrim fixed inset-0 z-overlay grid place-items-center p-4 duration-150 animate-in fade-in-0"
      role="dialog"
      aria-modal="true"
      onMouseDown={onClose}
    >
      <div onMouseDown={(event) => event.stopPropagation()}>
        <LoginPage embedded onSuccess={onClose} />
      </div>
    </div>
  );
}

function resolveAppPageFromLocation() {
  const redirect = legacyLibraryRedirect(window.location.pathname, window.location.search);
  if (redirect) {
    window.history.replaceState(window.history.state ?? {}, "", redirect + window.location.hash);
  }
  return currentAppPage();
}

function resolveRouteRenderKey() {
  return `${window.location.pathname}${window.location.search}`;
}

function AccessRequiredPage({ page, onOpenLogin }: { page: PageID; onOpenLogin: () => void }) {
  const { t } = useTranslation();
  const item = navItems.find((navItem) => navItem.id === page);
  const title = item ? navigationLabel(item, t) : t("app.thisPage");
  const needsLogin = item?.audience === "authenticated";
  return (
    <section className="rounded-lg border bg-card p-6">
      <div className="mb-3 grid h-10 w-10 place-items-center rounded-md bg-secondary text-secondary-foreground">
        <Lock className="h-5 w-5" />
      </div>
      <h2 className="text-lg font-semibold">{title}</h2>
      <p className="mt-2 text-sm text-muted-foreground">
        {needsLogin ? t("auth.signInToAccess") : t("auth.permissionRequired")}
      </p>
      {needsLogin && (
        <Button className="mt-4" onClick={onOpenLogin}>
          {t("account.signIn")}
        </Button>
      )}
    </section>
  );
}
