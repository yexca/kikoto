import { AlertTriangle, CheckCircle2, Loader2, Plus, Save, Wand2 } from "lucide-react";
import { useRef, useState, type FormEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { SettingsDisclosure } from "@/components/settings/SettingsSection";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { Input, NativeSelect, Textarea } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useLatestLoad } from "@/hooks/useLatestLoad";
import { api, type FileSource, type FileSourceDetectResult } from "@/lib/api";
import { wholeNumberFromInput } from "@/lib/numberInput";
import { sourceProvidesMetadata, withMetadataCapability } from "@/lib/remoteSourceCapabilities";
import { cn } from "@/lib/tailwindClassNames";

import { DLTreeSourceFields } from "./DLTreeSourceFields";

import {
  applyDetectResult,
  configuredSourceOrigins,
  DEFAULT_OPENLIST_SCAN_DEPTH,
  DLTREE_SOURCE_TYPE,
  emptyDLTreeSource,
  emptyOpenListSource,
  emptyRemoteSource,
  LEGACY_NUMBER178_SOURCE_TYPE,
  MAX_OPENLIST_SCAN_DEPTH,
  OPENLIST_SOURCE_TYPE,
  passwordFieldValue,
  remoteFallbackLanguage,
  REMOTE_FALLBACK_LANGUAGE_OPTIONS,
  storagePathPreview,
  storedPasswordKept,
  storedSignInOf,
  type StoredSignIn,
} from "./remoteSourceModel";

type DetectState =
  | { status: "idle" }
  | { status: "detecting" }
  | { status: "detected"; apiUrl: string }
  | { status: "failed"; tried: string[] }
  | { status: "error" };

/**
 * Adding a source starts from a single address and lets the server look for a
 * compatible API. Every endpoint field stays reachable under collapsed groups,
 * and they open on their own when detection cannot finish the job.
 */
export function RemoteSourceDialog({
  source,
  defaultSaveTemplate,
  editing,
  saving,
  readOnly = false,
  onChange,
  onSave,
  onClose,
}: {
  source: FileSource;
  defaultSaveTemplate: string;
  editing: boolean;
  saving: boolean;
  /** Demo opens existing sources for inspection; every field stays visible but cannot be changed. */
  readOnly?: boolean;
  onChange: (source: FileSource) => void;
  onSave: () => Promise<void>;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [address, setAddress] = useState("");
  const [detect, setDetect] = useState<DetectState>({ status: "idle" });
  const [showDetails, setShowDetails] = useState(editing);
  const [connectionOpen, setConnectionOpen] = useState(false);
  const detection = useLatestLoad();
  const [storedSignIn] = useState(() => storedSignInOf(source));
  const nameInput = useRef<HTMLInputElement>(null);
  const apiInput = useRef<HTMLInputElement>(null);
  const patch = (next: Partial<FileSource>) => onChange({ ...source, ...next });
  const patchEndpoint = (next: Partial<FileSource["endpoint"]>) =>
    onChange({ ...source, endpoint: { ...source.endpoint, ...next } });
  const legacyNumber178 = source.sourceType === LEGACY_NUMBER178_SOURCE_TYPE;
  const openList = source.sourceType === OPENLIST_SOURCE_TYPE;
  const dltree = source.sourceType === DLTREE_SOURCE_TYPE;
  // Neither an OpenList nor a DLTree source is detected from an address: its fields show at once.
  const manualType = openList || dltree;
  const configuredOrigins = configuredSourceOrigins(source.endpoint);
  const fallbackLanguage = remoteFallbackLanguage(source);
  const savePreview = storagePathPreview(
    source.config.saveRootTemplate?.trim() || defaultSaveTemplate,
    source.code.trim() || "source",
  );
  const sourceAddress = manualType ? source.endpoint.baseUrl || source.endpoint.apiUrl : source.endpoint.apiUrl;
  const canSave = Boolean(source.displayName.trim() && sourceAddress.trim()) && !saving && !readOnly;
  const chooseType = (sourceType: string) => {
    const template =
      sourceType === OPENLIST_SOURCE_TYPE
        ? emptyOpenListSource
        : sourceType === DLTREE_SOURCE_TYPE
          ? emptyDLTreeSource
          : emptyRemoteSource;
    // A detection still running answers for the old type's draft.
    detection.cancel();
    onChange({ ...template, displayName: source.displayName });
    setDetect({ status: "idle" });
    setShowDetails(sourceType !== emptyRemoteSource.sourceType);
  };

  const runDetect = async (event?: FormEvent) => {
    event?.preventDefault();
    const value = address.trim();
    if (!value || detect.status === "detecting") return;
    setDetect({ status: "detecting" });
    await detection.run((signal) => api.detectFileSource(value, signal), {
      onSuccess: (result: FileSourceDetectResult) => {
        onChange(applyDetectResult(source, result));
        setShowDetails(true);
        if (result.detected) {
          setDetect({ status: "detected", apiUrl: result.apiUrl });
          window.requestAnimationFrame(() => nameInput.current?.focus());
        } else {
          setDetect({ status: "failed", tried: result.tried });
          setConnectionOpen(true);
          window.requestAnimationFrame(() => apiInput.current?.focus());
        }
      },
      onError: () => setDetect({ status: "error" }),
    });
  };

  const enterManually = () => {
    setShowDetails(true);
    setConnectionOpen(true);
    window.requestAnimationFrame(() => nameInput.current?.focus());
  };

  return (
    <Dialog onClose={onClose} size="lg" dismissible={!saving}>
      <DialogHeader
        title={editing ? t("maintenance.library.editRemoteSource") : t("maintenance.library.addRemoteSource")}
        description={editing || manualType ? undefined : t("sourceSetup.addDescription")}
        onClose={onClose}
        closeLabel={t("maintenance.close")}
      />
      <DialogBody className="space-y-4">
        {!editing && (
          <Field label={t("sourceSetup.sourceType")}>
            <NativeSelect
              id="remote-source-type"
              value={manualType ? source.sourceType : "kikoeru_compatible"}
              disabled={readOnly}
              onChange={(event) => chooseType(event.target.value)}
            >
              <option value="kikoeru_compatible">{t("sourceSetup.typeKikoeru")}</option>
              <option value={OPENLIST_SOURCE_TYPE}>{t("sourceSetup.typeOpenList")}</option>
              <option value={DLTREE_SOURCE_TYPE}>{t("sourceSetup.typeDLTree")}</option>
            </NativeSelect>
          </Field>
        )}
        {!editing && !manualType && (
          <form className="space-y-2" onSubmit={(event) => void runDetect(event)}>
            <label className="block text-sm font-medium" htmlFor="remote-source-address">
              {t("sourceSetup.address")}
            </label>
            <div className="flex gap-2">
              <Input
                id="remote-source-address"
                className="min-w-0 flex-1"
                value={address}
                inputMode="url"
                autoComplete="url"
                autoFocus
                spellCheck={false}
                placeholder="https://kikoeru.example.invalid"
                onChange={(event) => {
                  setAddress(event.target.value);
                  if (detect.status !== "detecting") setDetect({ status: "idle" });
                }}
              />
              <Button type="submit" disabled={!address.trim() || detect.status === "detecting"}>
                {detect.status === "detecting" ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Wand2 className="h-4 w-4" />
                )}
                {detect.status === "detecting" ? t("sourceSetup.detecting") : t("sourceSetup.detect")}
              </Button>
            </div>
            <p className="text-xs text-muted-foreground">{t("sourceSetup.addressHint")}</p>
            {detect.status === "detected" && (
              <DetectNotice tone="success" title={t("sourceSetup.detectedTitle")}>
                <span className="break-all font-mono">{detect.apiUrl}</span>
              </DetectNotice>
            )}
            {(detect.status === "failed" || detect.status === "error") && (
              <DetectNotice tone="warning" title={t("sourceSetup.notDetectedTitle")}>
                {detect.status === "failed" ? t("sourceSetup.notDetectedDescription") : t("sourceSetup.detectError")}
              </DetectNotice>
            )}
            {!showDetails && (
              <button
                type="button"
                className="text-xs font-medium text-primary hover:underline"
                onClick={enterManually}
              >
                {t("sourceSetup.enterManually")}
              </button>
            )}
          </form>
        )}

        {(showDetails || manualType) && (
          <div className="space-y-4">
            <Field label={t("maintenance.library.name")}>
              <Input
                id="remote-source-name"
                ref={nameInput}
                value={source.displayName}
                readOnly={readOnly}
                onChange={(event) => patch({ displayName: event.target.value })}
              />
            </Field>

            <div className="flex items-center justify-between gap-4 rounded-lg border px-3 py-2.5">
              <div className="min-w-0">
                <div className="text-sm font-medium">{t("maintenance.library.enableSource")}</div>
                <div className="text-xs text-muted-foreground">{t("sourceSetup.enableDescription")}</div>
              </div>
              <Switch
                checked={source.enabled}
                disabled={readOnly}
                onCheckedChange={(enabled) => patch({ enabled })}
                aria-label={t("maintenance.library.enableSource")}
              />
            </div>

            {openList && (
              <OpenListFields source={source} storedSignIn={storedSignIn} readOnly={readOnly} onChange={onChange} />
            )}
            {dltree && (
              <DLTreeSourceFields source={source} storedSignIn={storedSignIn} readOnly={readOnly} onChange={onChange} />
            )}

            {!manualType && (
              <div className="flex items-center justify-between gap-4 rounded-lg border px-3 py-2.5">
                <div className="min-w-0">
                  <div className="text-sm font-medium">{t("sourceSetup.metadataCapability")}</div>
                  <div className="text-xs text-muted-foreground">{t("sourceSetup.metadataCapabilityDescription")}</div>
                </div>
                <Switch
                  checked={sourceProvidesMetadata(source)}
                  disabled={readOnly}
                  onCheckedChange={(enabled) => patch({ config: withMetadataCapability(source.config, enabled) })}
                  aria-label={t("sourceSetup.metadataCapability")}
                />
              </div>
            )}

            {!manualType && (
              <div className="flex items-center justify-between gap-4 rounded-lg border px-3 py-2.5">
                <div className="min-w-0">
                  <label htmlFor="remote-source-fallback-language" className="block text-sm font-medium">
                    {t("sourceSetup.fallbackLanguage")}
                  </label>
                  <div id="remote-source-fallback-language-description" className="text-xs text-muted-foreground">
                    {t("sourceSetup.fallbackLanguageDescription")}
                  </div>
                </div>
                <NativeSelect
                  id="remote-source-fallback-language"
                  aria-describedby="remote-source-fallback-language-description"
                  fieldSize="sm"
                  className="w-36 shrink-0"
                  value={fallbackLanguage.value}
                  disabled={readOnly}
                  onChange={(event) => patch({ config: { ...source.config, requestLanguage: event.target.value } })}
                >
                  {fallbackLanguage.custom && (
                    <option value={fallbackLanguage.value}>
                      {t("sourceSetup.customLanguage", { language: fallbackLanguage.value })}
                    </option>
                  )}
                  {REMOTE_FALLBACK_LANGUAGE_OPTIONS.map((option) => (
                    <option key={option.value} value={option.value}>
                      {t(option.labelKey)}
                    </option>
                  ))}
                </NativeSelect>
              </div>
            )}

            <div className={cn("overflow-hidden rounded-lg border", dltree && "hidden")}>
              {!openList && (
                <SettingsDisclosure
                  inset
                  title={t("sourceSetup.connection")}
                  description={source.endpoint.apiUrl.trim() || t("sourceSetup.connectionDescription")}
                  open={connectionOpen}
                  onToggle={setConnectionOpen}
                >
                  <div className="grid gap-3 px-4 py-3">
                    {legacyNumber178 && (
                      <Field
                        className="gap-1"
                        label={t("maintenance.library.sourceType")}
                        hint={t("maintenance.library.legacyAdapter")}
                      >
                        <NativeSelect value={source.sourceType} disabled>
                          <option value={LEGACY_NUMBER178_SOURCE_TYPE}>{LEGACY_NUMBER178_SOURCE_TYPE}</option>
                        </NativeSelect>
                      </Field>
                    )}
                    <Field className="gap-1" label={t("maintenance.library.apiUrl")} hint={t("sourceSetup.apiUrlHint")}>
                      <Input
                        ref={apiInput}
                        value={source.endpoint.apiUrl}
                        readOnly={readOnly}
                        spellCheck={false}
                        placeholder="https://api.kikoeru.example.invalid"
                        onChange={(event) => patchEndpoint({ apiUrl: event.target.value })}
                      />
                    </Field>
                    <Field className="gap-1" label={t("maintenance.library.publicSiteUrl")}>
                      <Input
                        value={source.endpoint.baseUrl}
                        readOnly={readOnly}
                        spellCheck={false}
                        onChange={(event) => patchEndpoint({ baseUrl: event.target.value })}
                      />
                    </Field>
                    <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_8rem]">
                      <Field className="gap-1" label={t("maintenance.library.workUrlTemplate")}>
                        <Input
                          value={source.endpoint.workUrlTemplate}
                          readOnly={readOnly}
                          spellCheck={false}
                          onChange={(event) => patchEndpoint({ workUrlTemplate: event.target.value })}
                        />
                      </Field>
                      <Field className="gap-1" label={t("maintenance.library.priority")}>
                        <Input
                          type="number"
                          min={1}
                          value={source.priority}
                          readOnly={readOnly}
                          step={1}
                          inputMode="numeric"
                          onChange={(event) => patch({ priority: wholeNumberFromInput(event.target.value) })}
                        />
                      </Field>
                    </div>
                    <Field className="gap-1" label={t("maintenance.library.fallbackUrl")}>
                      <Input
                        value={source.endpoint.fallbackUrl}
                        readOnly={readOnly}
                        spellCheck={false}
                        onChange={(event) => patchEndpoint({ fallbackUrl: event.target.value })}
                      />
                    </Field>
                  </div>
                </SettingsDisclosure>
              )}
              <div className={cn(!openList && "border-t")}>
                <SettingsDisclosure
                  inset
                  title={t("sourceSetup.networkStorage")}
                  description={t("sourceSetup.networkStorageDescription")}
                >
                  <div className="grid gap-3 px-4 py-3 text-sm">
                    <div className="flex items-start justify-between gap-4">
                      <div className="min-w-0">
                        <div className="font-medium">{t("maintenance.library.restrictOutboundHosts")}</div>
                        <p className="mt-1 text-xs text-muted-foreground">
                          {t("maintenance.library.restrictOutboundDescription")}
                        </p>
                      </div>
                      <Switch
                        checked={source.endpoint.restrictOutboundHosts ?? false}
                        disabled={readOnly}
                        onCheckedChange={(restrictOutboundHosts) => patchEndpoint({ restrictOutboundHosts })}
                        aria-label={t("maintenance.library.restrictOutboundHosts")}
                      />
                    </div>
                    {source.endpoint.restrictOutboundHosts && (
                      <div className="grid gap-3 rounded-md bg-muted/30 p-3">
                        <div>
                          <div className="text-xs font-medium">{t("maintenance.library.allowedConfiguredOrigins")}</div>
                          {configuredOrigins.length > 0 ? (
                            <div className="mt-1 flex flex-wrap gap-1.5">
                              {configuredOrigins.map((origin) => (
                                <Badge
                                  key={origin}
                                  variant="outline"
                                  className="max-w-full break-all font-mono text-2xs"
                                >
                                  {origin}
                                </Badge>
                              ))}
                            </div>
                          ) : (
                            <p className="mt-1 text-xs text-muted-foreground">
                              {t("maintenance.library.addValidOrigin")}
                            </p>
                          )}
                        </div>
                        <label className="grid gap-1.5">
                          <span className="text-xs font-medium">{t("maintenance.library.additionalAllowedHosts")}</span>
                          <Textarea
                            className="min-h-24 resize-y font-mono text-xs"
                            value={(source.endpoint.allowedHostPatterns ?? []).join("\n")}
                            readOnly={readOnly}
                            onChange={(event) =>
                              patchEndpoint({ allowedHostPatterns: event.target.value.split(/\r?\n/u) })
                            }
                            placeholder={"cdn.example.invalid\n*.media.example.invalid"}
                            aria-label={t("maintenance.library.additionalAllowedHosts")}
                          />
                          <span className="text-xs text-muted-foreground">
                            {t("maintenance.library.additionalAllowedDescription")}
                          </span>
                        </label>
                      </div>
                    )}
                    <label className="grid gap-1 border-t pt-3">
                      <span className="text-xs font-medium">{t("maintenance.library.savePathPreview")}</span>
                      <input
                        className="h-[var(--control-height)] rounded-[var(--control-radius)] border bg-muted px-3 font-mono text-xs text-muted-foreground outline-none"
                        value={savePreview}
                        readOnly
                      />
                      <span className="text-xs text-muted-foreground">
                        {t("maintenance.library.savePathDescription")}
                      </span>
                    </label>
                  </div>
                </SettingsDisclosure>
              </div>
            </div>
          </div>
        )}
      </DialogBody>
      <DialogFooter>
        <Button variant="outline" size="sm" onClick={onClose} disabled={saving}>
          {t("maintenance.cancel")}
        </Button>
        {(editing || showDetails) && (
          <Button size="sm" disabled={!canSave} onClick={() => void onSave()}>
            {saving ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : editing ? (
              <Save className="h-4 w-4" />
            ) : (
              <Plus className="h-4 w-4" />
            )}
            {editing ? t("maintenance.save") : t("maintenance.library.addSource")}
          </Button>
        )}
      </DialogFooter>
    </Dialog>
  );
}

/**
 * An OpenList source is an address, the folder its works are in, how deep to
 * look below it, and an optional sign-in. The stored password is never shown:
 * leaving the field empty keeps it while the username and address stay the
 * same.
 */
function OpenListFields({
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
    <div className="grid gap-3 rounded-lg border px-3 py-3">
      <Field className="gap-1" label={t("sourceSetup.openListAddress")}>
        <Input
          id="remote-source-openlist-address"
          value={source.endpoint.baseUrl}
          readOnly={readOnly}
          inputMode="url"
          spellCheck={false}
          placeholder="https://files.example.invalid"
          onChange={(event) =>
            onChange({
              ...source,
              endpoint: { ...source.endpoint, baseUrl: event.target.value, apiUrl: event.target.value },
            })
          }
        />
      </Field>
      <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_8rem]">
        <Field className="gap-1" label={t("sourceSetup.rootPath")} hint={t("sourceSetup.rootPathHint")}>
          <Input
            id="remote-source-root-path"
            value={source.config.rootPath ?? "/"}
            readOnly={readOnly}
            spellCheck={false}
            onChange={(event) => onChange({ ...source, config: { ...source.config, rootPath: event.target.value } })}
          />
        </Field>
        <Field className="gap-1" label={t("sourceSetup.scanDepth")}>
          <Input
            id="remote-source-scan-depth"
            type="number"
            min={1}
            max={MAX_OPENLIST_SCAN_DEPTH}
            step={1}
            inputMode="numeric"
            value={source.config.scanDepth ?? DEFAULT_OPENLIST_SCAN_DEPTH}
            readOnly={readOnly}
            onChange={(event) =>
              onChange({
                ...source,
                config: {
                  ...source.config,
                  scanDepth: Math.min(MAX_OPENLIST_SCAN_DEPTH, Math.max(1, wholeNumberFromInput(event.target.value))),
                },
              })
            }
          />
        </Field>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field className="gap-1" label={t("sourceSetup.username")}>
          <Input
            id="remote-source-username"
            value={credential.username}
            readOnly={readOnly}
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => patchCredential({ username: event.target.value })}
          />
        </Field>
        <Field className="gap-1" label={t("sourceSetup.signInPhrase")}>
          <Input
            id="remote-source-password"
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
          className="justify-self-start text-xs font-medium text-primary hover:underline disabled:opacity-50"
          disabled={readOnly}
          onClick={() => patchCredential({ password: "", hasPassword: false })}
        >
          {t("sourceSetup.clearStoredSignIn")}
        </button>
      )}
      <Field className="gap-1" label={t("maintenance.library.priority")}>
        <Input
          type="number"
          min={1}
          className="w-32"
          value={source.priority}
          readOnly={readOnly}
          step={1}
          inputMode="numeric"
          onChange={(event) => onChange({ ...source, priority: wholeNumberFromInput(event.target.value) })}
        />
      </Field>
    </div>
  );
}

function DetectNotice({ tone, title, children }: { tone: "success" | "warning"; title: string; children: ReactNode }) {
  const Icon = tone === "success" ? CheckCircle2 : AlertTriangle;
  return (
    <div
      role="status"
      className={cn(
        "flex items-start gap-2.5 rounded-lg border px-3 py-2.5 text-xs",
        tone === "success"
          ? "border-success-border bg-success-surface text-success-foreground"
          : "border-warning-border bg-warning-surface text-warning-foreground",
      )}
    >
      <Icon className="mt-0.5 h-4 w-4 shrink-0" />
      <div className="min-w-0 space-y-0.5">
        <div className="font-semibold">{title}</div>
        <div>{children}</div>
      </div>
    </div>
  );
}
