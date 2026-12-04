import { useTranslation } from "react-i18next";

import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import type { FileSource } from "@/lib/api";
import { wholeNumberFromInput } from "@/lib/numberInput";

import {
  DEFAULT_DLTREE_SYNC_INTERVAL_HOURS,
  MAX_DLTREE_SYNC_INTERVAL_HOURS,
  passwordFieldValue,
  storedPasswordKept,
  type StoredSignIn,
} from "./remoteSourceModel";

/**
 * A DLTree source is an address, an optional access token, and how often its
 * list is synced. The stored token is never shown: leaving the field empty
 * keeps it while the address stays the same.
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
    <div className="grid gap-3 rounded-lg border px-3 py-3">
      <p className="text-xs text-muted-foreground">{t("sourceSetup.dltreeDescription")}</p>
      <Field className="gap-1" label={t("sourceSetup.dltreeAddress")}>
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
      <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_8rem]">
        <Field className="gap-1" label={t("sourceSetup.dltreeCredential")} hint={t("sourceSetup.dltreeCredentialHint")}>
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
        <Field className="gap-1" label={t("sourceSetup.syncIntervalHours")}>
          <Input
            id="remote-source-dltree-interval"
            type="number"
            min={1}
            max={MAX_DLTREE_SYNC_INTERVAL_HOURS}
            step={1}
            inputMode="numeric"
            value={source.config.syncIntervalHours ?? DEFAULT_DLTREE_SYNC_INTERVAL_HOURS}
            readOnly={readOnly}
            onChange={(event) =>
              onChange({
                ...source,
                config: {
                  ...source.config,
                  syncIntervalHours: Math.min(
                    MAX_DLTREE_SYNC_INTERVAL_HOURS,
                    Math.max(1, wholeNumberFromInput(event.target.value)),
                  ),
                },
              })
            }
          />
        </Field>
      </div>
      {kept && (
        <button
          type="button"
          className="justify-self-start text-xs font-medium text-primary hover:underline disabled:opacity-50"
          disabled={readOnly}
          onClick={() => patchCredential({ password: "", hasPassword: false })}
        >
          {t("sourceSetup.clearStoredCredential")}
        </button>
      )}
    </div>
  );
}
