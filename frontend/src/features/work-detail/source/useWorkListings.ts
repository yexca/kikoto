import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { forgetListedSources } from "@/components/work-card/listedSources";
import { toastFromError, useToast } from "@/components/ui/toast";
import { api, type DLTreeWorkSource } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

export type WorkListings = {
  code: string;
  /** Every enabled DLTree source with its answer for the code; empty until the synced lists answered. */
  sources: DLTreeWorkSource[];
  checking: boolean;
  canCheck: boolean;
  /** Asks each source about the code now. Reports its own failure and resolves to whether every source answered. */
  check: () => Promise<boolean>;
};

/**
 * The DLTree sources that list a work. A listed work is known to the index
 * only: it cannot be played, Tracked, or Fetched from there. Opening a work
 * reads the synced lists; only `check` asks the sources, and it keeps their
 * answers. An empty code, such as a custom work's, asks nothing.
 */
export function useWorkListings(code: string): WorkListings {
  const { t } = useTranslation();
  const auth = useAuth();
  const toast = useToast();
  const [answer, setAnswer] = useState<{ code: string; sources: DLTreeWorkSource[] } | null>(null);
  // The code a check is running for; the page stays mounted across works.
  const [checkingCode, setCheckingCode] = useState<string | null>(null);
  const currentCode = useRef(code);
  const known = answer?.code === code ? answer.sources : null;

  useEffect(() => {
    currentCode.current = code;
    if (!code) return;
    // Listings are a hint: a viewer who may not read them sees nothing.
    return startLoad((signal) => api.getWorkDLTreeListings(code, signal), {
      onSuccess: ({ sources }) => setAnswer({ code, sources }),
    });
  }, [code]);

  const check = async () => {
    // Without an enabled DLTree source there is nobody to ask.
    if (!code || known?.length === 0) return true;
    setCheckingCode(code);
    try {
      const { sources } = await api.checkWorkDLTreeListings(code);
      // The work may have changed while the sources answered; the cards still learn the answer.
      if (currentCode.current === code) setAnswer({ code, sources });
      forgetListedSources();
      if (!sources.some((source) => source.checkError)) return true;
      toast.warning(t("libraryDetail.dltreeCheckFailed"));
    } catch (error) {
      toast.notify(toastFromError(error, t("libraryDetail.dltreeCheckFailed")));
    } finally {
      setCheckingCode((current) => (current === code ? null : current));
    }
    return false;
  };

  return {
    code,
    sources: known ?? [],
    checking: checkingCode !== null && checkingCode === code,
    canCheck: !auth.demoMode && auth.hasPermission("remote:track"),
    check,
  };
}
