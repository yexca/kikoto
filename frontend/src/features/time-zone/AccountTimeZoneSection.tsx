import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { AutosaveStatus, useAutosaveStatus } from "@/components/settings/AutosaveStatus";
import { SettingsSection } from "@/components/settings/SettingsSection";
import { toastFromError, useToast } from "@/components/ui/toast";
import { api } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { deviceTimeZone, setListeningTimeZone } from "@/lib/timeZone";

import { TimeZoneSelect } from "./TimeZoneSelect";

/** The id a Settings link scrolls to. */
export const ACCOUNT_TIME_ZONE_SECTION_ID = "settings-section-time-zone";

/**
 * The account's time zone: automatic, which follows the device in use, or one
 * IANA zone for every device. The zone decides where a day starts in the
 * account's listening report. A choice saves at once and reaches this tab's
 * player; a failed save returns to the saved zone.
 */
export function AccountTimeZoneSection({ readOnly }: { readOnly: boolean }) {
  const { t } = useTranslation();
  const toast = useToast();
  // The saved zone; an empty string is automatic, and null is not loaded yet.
  const [saved, setSaved] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [loadError, setLoadError] = useState<unknown>(null);
  const [saving, setSaving] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const autosave = useAutosaveStatus();

  useEffect(() => {
    setLoadError(null);
    return startLoad((signal) => api.getUserPreferences(signal), {
      onSuccess: (preferences) => {
        const next = preferences.timeZone ?? "";
        setSaved(next);
        setDraft(next);
      },
      onError: setLoadError,
    });
  }, [attempt]);

  const save = async (zone: string) => {
    setDraft(zone);
    setSaving(true);
    try {
      const preferences = await api.updateUserPreferences({ timeZone: zone || null });
      const next = preferences.timeZone ?? "";
      setSaved(next);
      setDraft(next);
      setListeningTimeZone(preferences.timeZone ?? null);
      return true;
    } catch (error) {
      setDraft(saved ?? "");
      toast.notify(toastFromError(error, t("timeZone.saveFailed")));
      return false;
    } finally {
      setSaving(false);
    }
  };

  const choose = (zone: string) => {
    if (readOnly || saving || saved === null || zone === saved) return;
    void autosave.track(save(zone));
  };

  const device = deviceTimeZone() ?? "UTC";
  return (
    <SettingsSection
      id={ACCOUNT_TIME_ZONE_SECTION_ID}
      className="scroll-mt-[calc(var(--header-height)+var(--safe-area-top)+1rem)]"
      title={t("timeZone.title")}
      action={
        <>
          <AutosaveStatus state={autosave.state} />
          <TimeZoneSelect
            id="account-time-zone"
            value={draft}
            followLabel={t("timeZone.auto", { zone: device })}
            inUse={[saved, device]}
            disabled={readOnly || saving || saved === null}
            ariaLabel={t("timeZone.title")}
            onChange={choose}
          />
        </>
      }
    >
      {loadError !== null && (
        <FailureNotice
          className="my-3"
          size="line"
          title={t("timeZone.loadFailed")}
          error={loadError}
          onRetry={() => setAttempt((value) => value + 1)}
        />
      )}
    </SettingsSection>
  );
}
