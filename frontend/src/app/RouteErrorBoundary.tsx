import { Component, type ReactNode } from "react";
import { RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { useReloadAfterOutage, useServerReachability } from "@/hooks/useServerReachability";
import { isChunkLoadError, reloadApp } from "@/lib/chunkLoadError";
import { ServerConnectionError } from "@/lib/connectionFailure";
import { retryFailedChunks } from "@/lib/preloadableComponent";
import { reportUnansweredRequest } from "@/lib/serverReachability";

type RouteErrorBoundaryProps = {
  children: ReactNode;
  onOpenLibrary: () => void;
  resetKey: string;
};

type RouteErrorBoundaryState = {
  error: { thrown: unknown } | null;
  resetKey: string;
};

export class RouteErrorBoundary extends Component<RouteErrorBoundaryProps, RouteErrorBoundaryState> {
  state: RouteErrorBoundaryState = { error: null, resetKey: this.props.resetKey };

  static getDerivedStateFromProps(
    props: RouteErrorBoundaryProps,
    state: RouteErrorBoundaryState,
  ): RouteErrorBoundaryState | null {
    if (props.resetKey === state.resetKey) return null;
    // A page left after its code failed to load gets another try when it opens again.
    if (state.error) retryFailedChunks();
    return { error: null, resetKey: props.resetKey };
  }

  static getDerivedStateFromError(error: unknown): Partial<RouteErrorBoundaryState> {
    return { error: { thrown: error } };
  }

  componentDidCatch(error: unknown) {
    // The page's code did not arrive: the server is out of reach, or it no longer has this version.
    if (isChunkLoadError(error)) reportUnansweredRequest();
  }

  private retry = () => {
    retryFailedChunks();
    this.setState({ error: null });
  };

  private openLibrary = () => {
    this.retry();
    this.props.onOpenLibrary();
  };

  render() {
    if (!this.state.error) return this.props.children;
    return <RouteFailure error={this.state.error.thrown} onRetry={this.retry} onOpenLibrary={this.openLibrary} />;
  }
}

function RouteFailure({
  error,
  onRetry,
  onOpenLibrary,
}: {
  error: unknown;
  onRetry: () => void;
  onOpenLibrary: () => void;
}) {
  const { t } = useTranslation();
  const chunkMissing = isChunkLoadError(error);
  const outage = useServerReachability().status !== "online" && chunkMissing;
  useReloadAfterOutage(chunkMissing, onRetry);
  const openLibrary = (
    <Button variant="outline" size="sm" onClick={onOpenLibrary}>
      {t("notFound.openLibrary")}
    </Button>
  );

  return (
    <div className="py-5 pl-[max(1rem,var(--safe-area-left))] pr-[max(1rem,var(--safe-area-right))] lg:px-6">
      {outage ? (
        <FailureNotice title={<RouteFailureTitle text={t("notFound.pageUnavailable")} />} error={outageError} />
      ) : chunkMissing ? (
        // Retrying would request the same missing chunk; the new app shell names the current ones.
        <FailureNotice
          title={<RouteFailureTitle text={t("notFound.staleVersionTitle")} />}
          reason={t("notFound.staleVersionMessage")}
          action={
            <>
              <Button size="sm" onClick={reloadApp}>
                <RefreshCw className="h-4 w-4" aria-hidden="true" />
                {t("notFound.reloadApp")}
              </Button>
              {openLibrary}
            </>
          }
        />
      ) : (
        <FailureNotice
          title={<RouteFailureTitle text={t("notFound.pageUnavailable")} />}
          reason={t("notFound.routeErrorMessage")}
          onRetry={onRetry}
          retryLabel={t("notFound.retryPage")}
          action={openLibrary}
        />
      )}
    </div>
  );
}

const outageError = new ServerConnectionError(null);

function RouteFailureTitle({ text }: { text: string }) {
  return <h2 className="text-lg font-semibold">{text}</h2>;
}
