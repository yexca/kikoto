import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { Skeleton } from "@/components/ui/skeleton";
import { toastFromError, useToast } from "@/components/ui/toast";
import { api, type UserPreferences } from "@/lib/api";
import { currentClientStorageScope } from "@/lib/clientStorageScope";
import { startLoad } from "@/lib/effectScope";
import { renewRecommendationSession, USER_PREFERENCES_CHANGED } from "@/lib/recommendationSession";
import { FolderPreferences, reweightDirectoryRoutingRules } from "./FolderPreferences";
import { RecommendationPreferences } from "./RecommendationPreferences";

export function UserPreferencePanels({
  userId,
  section,
  readOnly,
}: {
  userId: number;
  section: "playback" | "recommendation";
  readOnly: boolean;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [preferences, setPreferences] = useState<UserPreferences | null>(null);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [retry, setRetry] = useState(0);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    setPreferences(null);
    setLoadError(null);
    return startLoad((signal) => api.getUserPreferences(signal), {
      onSuccess: setPreferences,
      onError: setLoadError,
    });
  }, [userId, retry]);
  const save = async () => {
    if (!preferences || saving || readOnly) return;
    setSaving(true);
    try {
      const next = await api.updateUserPreferences(
        section === "playback"
          ? {
              directoryRoutingRules: preferences.directoryRoutingRules,
            }
          : {
              recommendationConfig: preferences.recommendationConfig,
              recommendationThreshold: preferences.recommendationThreshold,
            },
      );
      setPreferences(next);
      const scope = currentClientStorageScope(userId);
      if (section === "recommendation") renewRecommendationSession(scope);
      window.dispatchEvent(new CustomEvent(USER_PREFERENCES_CHANGED, { detail: scope }));
      toast.success(t("maintenance.settingsSaved"));
    } catch (error) {
      toast.notify(toastFromError(error, t("failure.settingsSave")));
    } finally {
      setSaving(false);
    }
  };
  if (loadError !== null)
    return (
      <FailureNotice
        title={t("failure.preferencesLoad")}
        error={loadError}
        onRetry={() => setRetry((value) => value + 1)}
      />
    );
  if (!preferences)
    return (
      <div role="status" aria-label={t("common.loading")}>
        <Skeleton reveal className="min-h-40 rounded-lg border" />
      </div>
    );
  return (
    <fieldset disabled={readOnly || saving} aria-busy={saving} className="min-w-0 border-0 p-0">
      {section === "playback" ? (
        <FolderPreferences
          rules={preferences.directoryRoutingRules}
          onRulesChange={(rules) =>
            setPreferences({ ...preferences, directoryRoutingRules: reweightDirectoryRoutingRules(rules) })
          }
          onSave={save}
        />
      ) : (
        <RecommendationPreferences
          config={preferences.recommendationConfig}
          defaults={preferences.recommendationDefaults}
          threshold={preferences.recommendationThreshold}
          onConfigChange={(recommendationConfig) =>
            setPreferences((current) => (current ? { ...current, recommendationConfig } : current))
          }
          onThresholdChange={(recommendationThreshold) =>
            setPreferences((current) => (current ? { ...current, recommendationThreshold } : current))
          }
          onSave={save}
        />
      )}
    </fieldset>
  );
}
