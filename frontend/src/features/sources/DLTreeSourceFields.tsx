import { useTranslation } from "react-i18next";

import { SettingsNumberInput, SettingsRow } from "@/components/settings/SettingsSection";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import type { FileSource } from "@/lib/api";

import {
  DEFAULT_DLTREE_SYNC_INTERVAL_HOURS,
  MAX_DLTREE_SYNC_INTERVAL_HOURS,
  passwordFieldValue,
  storedPasswordKept,
  type StoredSignIn,
} from "./remoteSourceModel";

/**
 * A DLTree source's connection: an address and an optional access token. The
 * stored token is never shown: leaving the field empty keeps it while the
 * address stays the same.
 */
export function DLTreeSourceFields({
  source,
  storedSignIn,
  readOnly,
  onChange,
}: {
  source: FileSource;
  storedSignIn: StoredSignIn;
  readOnly: boolean;
  onChange: (source: FileSource) => void;
}) {
  const { t } = useTranslation();
  const credential = source.credential ?? { username: "", hasPassword: false };
  const kept = storedPasswordKept(source, storedSignIn);
  const patchCredential = (next: Partial<NonNullable<FileSource["credential"]>>) =>
    onChange({ ...source, credential: { ...credential, username: "", ...next } });
  return (
    <>
      <Field label={t("sourceSetup.dltreeAddress")}>
        <Input
          id="remote-source-dltree-address"
          value={source.endpoint.baseUrl}
          readOnly={readOnly}
          inputMode="url"
          spellCheck={false}
          placeholder="http://index.example.invalid:8080"
          onChange={(event) =>
            onChange({
              ...source,
              endpoint: { ...source.endpoint, baseUrl: event.target.value, apiUrl: event.target.value },
            })
          }
        />
      </Field>
      <Field label={t("sourceSetup.dltreeCredential")} hint={t("sourceSetup.dltreeCredentialHint")}>
        <Input
          id="remote-source-dltree-token"
          type="password"
          value={credential.password ?? ""}
          readOnly={readOnly}
          autoComplete="new-password"
          placeholder={
            kept
              ? t("sourceSetup.storedCredentialKept")
              : credential.hasPassword
                ? t("sourceSetup.storedSignInReenter")
                : ""
          }
          onChange={(event) => patchCredential({ password: passwordFieldValue(event.target.value, credential) })}
        />
      </Field>
      {kept && (
        <button
          type="button"
          className="-mt-2 block text-xs font-medium text-primary hover:underline disabled:opacity-50"
          disabled={readOnly}
          onClick={() => patchCredential({ password: "", hasPassword: false })}
        >
          {t("sourceSetup.clearStoredCredential")}
        </button>
      )}
    </>
  );
}

/**
 * Whether a DLTree source syncs on its own, and how often. A source without
 * automatic sync changes its list only through Sync now, so the interval shows
 * only while automatic sync is on.
 */
export function DLTreeSyncRows({
  source,
  readOnly,
  onChange,
}: {
  source: FileSource;
  readOnly: boolean;
  onChange: (source: FileSource) => void;
}) {
  const { t } = useTranslation();
  const autoSync = Boolean(source.config.autoSync);
  const patchConfig = (next: Partial<FileSource["config"]>) =>
    onChange({ ...source, config: { ...source.config, ...next } });
  return (
    <>
      <SettingsRow title={t("sourceSetup.autoSync")} description={t("sourceSetup.autoSyncDescription")}>
        <Switch
          checked={autoSync}
          disabled={readOnly}
          onCheckedChange={(next) => patchConfig({ autoSync: next })}
          aria-label={t("sourceSetup.autoSync")}
        />
      </SettingsRow>
      {autoSync && (
        <SettingsRow title={t("sourceSetup.syncIntervalHours")} htmlFor="remote-source-dltree-interval">
          <SettingsNumberInput
            id="remote-source-dltree-interval"
            label={t("sourceSetup.syncIntervalHours")}
            value={source.config.syncIntervalHours ?? DEFAULT_DLTREE_SYNC_INTERVAL_HOURS}
            min={1}
            max={MAX_DLTREE_SYNC_INTERVAL_HOURS}
            integer
            unit={t("sourceSetup.hours")}
            disabled={readOnly}
            onChange={(hours) =>
              patchConfig({ syncIntervalHours: Math.min(MAX_DLTREE_SYNC_INTERVAL_HOURS, Math.max(1, hours)) })
            }
          />
        </SettingsRow>
      )}
    </>
  );
}
