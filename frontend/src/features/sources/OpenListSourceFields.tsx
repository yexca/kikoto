import { useTranslation } from "react-i18next";

import { SettingsRow } from "@/components/settings/SettingsSection";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import type { FileSource } from "@/lib/api";

import { passwordFieldValue, storedPasswordKept, type StoredSignIn } from "./remoteSourceModel";

/**
 * An OpenList source's connection below its address: the folder its works are
 * in and an optional sign-in. The stored password is never shown: leaving the
 * field empty keeps it while the username and address stay the same. Folder
 * levels and priority are rows of the dialog's settings list.
 */
export function OpenListSourceFields({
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
    onChange({ ...source, credential: { ...credential, ...next } });
  return (
    <>
      <Field label={t("sourceSetup.rootPath")} hint={t("sourceSetup.rootPathHint")}>
        <Input
          id="remote-source-root-path"
          value={source.config.rootPath ?? "/"}
          readOnly={readOnly}
          spellCheck={false}
          onChange={(event) => onChange({ ...source, config: { ...source.config, rootPath: event.target.value } })}
        />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field className="min-w-0" label={t("sourceSetup.username")}>
          <Input
            id="remote-source-username"
            className="w-full min-w-0"
            value={credential.username}
            readOnly={readOnly}
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => patchCredential({ username: event.target.value })}
          />
        </Field>
        <Field className="min-w-0" label={t("sourceSetup.signInPhrase")}>
          <Input
            id="remote-source-password"
            className="w-full min-w-0"
            type="password"
            value={credential.password ?? ""}
            readOnly={readOnly}
            autoComplete="new-password"
            placeholder={
              kept
                ? t("sourceSetup.storedSignInKept")
                : credential.hasPassword
                  ? t("sourceSetup.storedSignInReenter")
                  : ""
            }
            onChange={(event) => patchCredential({ password: passwordFieldValue(event.target.value, credential) })}
          />
        </Field>
      </div>
      {kept && (
        <button
          type="button"
          className="-mt-2 block text-xs font-medium text-primary hover:underline disabled:opacity-50"
          disabled={readOnly}
          onClick={() => patchCredential({ password: "", hasPassword: false })}
        >
          {t("sourceSetup.clearStoredSignIn")}
        </button>
      )}
    </>
  );
}

/**
 * Whether a source fills the cards of the works it finds new, an OpenList
 * source after each index run and a DLTree source after each sync, and
 * whether that fill also caches their covers. The cover option shows only
 * while the fill is on.
 */
export function OpenListAutoFillRows({
  source,
  readOnly,
  description,
  onChange,
}: {
  source: FileSource;
  readOnly: boolean;
  /** What the fill asks for, in the source type's terms. */
  description: string;
  onChange: (source: FileSource) => void;
}) {
  const { t } = useTranslation();
  const autoFill = Boolean(source.config.autoFillCards);
  const patchConfig = (next: Partial<FileSource["config"]>) =>
    onChange({ ...source, config: { ...source.config, ...next } });
  return (
    <>
      <SettingsRow title={t("sourceSetup.autoFillCards")} description={description}>
        <Switch
          checked={autoFill}
          disabled={readOnly}
          onCheckedChange={(next) =>
            patchConfig({ autoFillCards: next, autoFillCovers: next && source.config.autoFillCovers })
          }
          aria-label={t("sourceSetup.autoFillCards")}
        />
      </SettingsRow>
      {autoFill && (
        <SettingsRow title={t("sourceSetup.autoFillCovers")}>
          <Switch
            checked={Boolean(source.config.autoFillCovers)}
            disabled={readOnly}
            onCheckedChange={(next) => patchConfig({ autoFillCovers: next })}
            aria-label={t("sourceSetup.autoFillCovers")}
          />
        </SettingsRow>
      )}
    </>
  );
}
