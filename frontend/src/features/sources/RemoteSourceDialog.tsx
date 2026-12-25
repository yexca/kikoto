import { AlertTriangle, CheckCircle2, Loader2, Plus, Save, Wand2 } from "lucide-react";
import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { PresetDialogBody, presetDialogClassName, type PresetPicker } from "@/components/settings/PresetDialogBody";
import { SettingsDisclosure, SettingsNumberInput, SettingsRow } from "@/components/settings/SettingsSection";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { Input, NativeSelect, Textarea } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useLatestLoad } from "@/hooks/useLatestLoad";
import { api, type FileSource, type FileSourceDetectResult } from "@/lib/api";
import { sourceProvidesMetadata, withMetadataCapability } from "@/lib/remoteSourceCapabilities";
import { cn } from "@/lib/tailwindClassNames";

import { DLTreeSourceFields, DLTreeSyncRows } from "./DLTreeSourceFields";
import { OpenListAutoFillRows, OpenListSourceFields } from "./OpenListSourceFields";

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
  remoteFallbackLanguage,
  REMOTE_FALLBACK_LANGUAGE_OPTIONS,
  storagePathPreview,
  storedSignInOf,
} from "./remoteSourceModel";

const SOURCE_TYPE_CHOICES = [
  { value: "kikoeru_compatible", labelKey: "sourceSetup.typeKikoeru" },
  { value: OPENLIST_SOURCE_TYPE, labelKey: "sourceSetup.typeOpenList" },
  { value: DLTREE_SOURCE_TYPE, labelKey: "sourceSetup.typeDLTree" },
] as const;

type DetectState =
  | { status: "idle" }
  | { status: "detecting" }
  | { status: "detected"; apiUrl: string }
  | { status: "failed"; tried: string[] }
  | { status: "error"; error: unknown };

/**
 * The source types sit in a rail beside one form of a fixed height, so
 * choosing a type, detecting an address, or opening a group scrolls the form
 * instead of resizing the dialog. A Kikoeru-compatible source starts from one
 * address that the server probes for a compatible API; every endpoint field
 * stays reachable under collapsed groups, and Connection details opens on its
 * own when detection cannot finish the job. A saved source keeps its type.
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
  const selectedType = manualType ? source.sourceType : "kikoeru_compatible";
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
    // The address belongs to the draft just discarded.
    setAddress("");
    setDetect({ status: "idle" });
  };
  const picker: PresetPicker = {
    label: t("sourceSetup.sourceType"),
    items: SOURCE_TYPE_CHOICES.map((choice) => ({ id: choice.value, label: t(choice.labelKey) })),
    selectedId: selectedType,
    locked: editing,
    onSelect: (sourceType) => {
      if (sourceType !== selectedType) chooseType(sourceType);
    },
  };

  const runDetect = async (event?: FormEvent) => {
    event?.preventDefault();
    const value = address.trim();
    if (!value || detect.status === "detecting") return;
    setDetect({ status: "detecting" });
    await detection.run((signal) => api.detectFileSource(value, signal), {
      onSuccess: (result: FileSourceDetectResult) => {
        onChange(applyDetectResult(source, result));
        if (result.detected) {
          setDetect({ status: "detected", apiUrl: result.apiUrl });
          window.requestAnimationFrame(() => nameInput.current?.focus());
        } else {
          setDetect({ status: "failed", tried: result.tried });
          setConnectionOpen(true);
          window.requestAnimationFrame(() => apiInput.current?.focus());
        }
      },
      onError: (error) => setDetect({ status: "error", error }),
    });
  };

  return (
    <Dialog onClose={onClose} size="xl" className={presetDialogClassName} dismissible={!saving}>
      <DialogHeader
        title={editing ? t("maintenance.library.editRemoteSource") : t("maintenance.library.addRemoteSource")}
        onClose={onClose}
        closeLabel={t("maintenance.close")}
      />
      <PresetDialogBody picker={picker} disabled={readOnly}>
        <div className="grid gap-4">
          {!editing && (dltree || !manualType) && (
            <p className="text-xs leading-5 text-muted-foreground">
              {dltree ? t("sourceSetup.dltreeDescription") : t("sourceSetup.kikoeruDescription")}
            </p>
          )}
          {!editing && !manualType && (
            <form className="grid gap-1.5 text-sm" onSubmit={(event) => void runDetect(event)}>
              <label className="font-medium" htmlFor="remote-source-address">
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
                  aria-describedby="remote-source-address-status"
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
              <DetectStatus id="remote-source-address-status" detect={detect} />
            </form>
          )}
          {openList && (
            <ServerAddressField
              id="remote-source-openlist-address"
              label={t("sourceSetup.openListAddress")}
              placeholder="https://files.example.invalid"
              source={source}
              readOnly={readOnly}
              onChange={onChange}
            />
          )}
          {dltree && (
            <ServerAddressField
              id="remote-source-dltree-address"
              label={t("sourceSetup.dltreeAddress")}
              placeholder="http://index.example.invalid:8080"
              source={source}
              readOnly={readOnly}
              onChange={onChange}
            />
          )}
          <Field label={t("maintenance.library.name")}>
            <Input
              id="remote-source-name"
              ref={nameInput}
              value={source.displayName}
              readOnly={readOnly}
              onChange={(event) => patch({ displayName: event.target.value })}
            />
          </Field>
          {openList && (
            <OpenListSourceFields source={source} storedSignIn={storedSignIn} readOnly={readOnly} onChange={onChange} />
          )}
          {dltree && (
            <DLTreeSourceFields source={source} storedSignIn={storedSignIn} readOnly={readOnly} onChange={onChange} />
          )}

          <div className="mt-1 divide-y border-y">
            <SettingsRow title={t("maintenance.library.enableSource")}>
              <Switch
                checked={source.enabled}
                disabled={readOnly}
                onCheckedChange={(enabled) => patch({ enabled })}
                aria-label={t("maintenance.library.enableSource")}
              />
            </SettingsRow>
            {dltree && <DLTreeSyncRows source={source} readOnly={readOnly} onChange={onChange} />}
            {(openList || dltree) && (
              <OpenListAutoFillRows
                source={source}
                readOnly={readOnly}
                description={t(
                  dltree ? "sourceSetup.dltreeAutoFillCardsDescription" : "sourceSetup.autoFillCardsDescription",
                )}
                onChange={onChange}
              />
            )}
            {!manualType && (
              <SettingsRow
                title={t("sourceSetup.metadataCapability")}
                description={t("sourceSetup.metadataCapabilityDescription")}
              >
                <Switch
                  checked={sourceProvidesMetadata(source)}
                  disabled={readOnly}
                  onCheckedChange={(enabled) => patch({ config: withMetadataCapability(source.config, enabled) })}
                  aria-label={t("sourceSetup.metadataCapability")}
                />
              </SettingsRow>
            )}
            {!manualType && (
              <SettingsRow
                title={t("sourceSetup.fallbackLanguage")}
                description={
                  <span id="remote-source-fallback-language-description">
                    {t("sourceSetup.fallbackLanguageDescription")}
                  </span>
                }
              >
                <NativeSelect
                  id="remote-source-fallback-language"
                  aria-label={t("sourceSetup.fallbackLanguage")}
                  aria-describedby="remote-source-fallback-language-description"
                  className="w-36"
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
              </SettingsRow>
            )}
            {openList && (
              <SettingsRow title={t("sourceSetup.scanDepth")} htmlFor="remote-source-scan-depth">
                <SettingsNumberInput
                  id="remote-source-scan-depth"
                  label={t("sourceSetup.scanDepth")}
                  value={source.config.scanDepth ?? DEFAULT_OPENLIST_SCAN_DEPTH}
                  min={1}
                  max={MAX_OPENLIST_SCAN_DEPTH}
                  integer
                  unit={t("sourceSetup.levels")}
                  disabled={readOnly}
                  onChange={(depth) =>
                    patch({
                      config: { ...source.config, scanDepth: Math.min(MAX_OPENLIST_SCAN_DEPTH, Math.max(1, depth)) },
                    })
                  }
                />
              </SettingsRow>
            )}
            {!dltree && (
              <SettingsRow title={t("maintenance.library.priority")} htmlFor="remote-source-priority">
                <SettingsNumberInput
                  id="remote-source-priority"
                  label={t("maintenance.library.priority")}
                  value={source.priority}
                  min={1}
                  integer
                  disabled={readOnly}
                  onChange={(priority) => patch({ priority })}
                />
              </SettingsRow>
            )}
            {!manualType && (
              <SettingsDisclosure
                title={t("sourceSetup.connection")}
                description={source.endpoint.apiUrl.trim() || t("sourceSetup.connectionDescription")}
                open={connectionOpen}
                onToggle={setConnectionOpen}
              >
                <div className="grid gap-4 py-4 pl-6">
                  {legacyNumber178 && (
                    <Field label={t("maintenance.library.sourceType")} hint={t("maintenance.library.legacyAdapter")}>
                      <NativeSelect value={source.sourceType} disabled>
                        <option value={LEGACY_NUMBER178_SOURCE_TYPE}>{LEGACY_NUMBER178_SOURCE_TYPE}</option>
                      </NativeSelect>
                    </Field>
                  )}
                  <Field label={t("maintenance.library.apiUrl")} hint={t("sourceSetup.apiUrlHint")}>
                    <Input
                      ref={apiInput}
                      value={source.endpoint.apiUrl}
                      readOnly={readOnly}
                      spellCheck={false}
                      placeholder="https://api.kikoeru.example.invalid"
                      onChange={(event) => patchEndpoint({ apiUrl: event.target.value })}
                    />
                  </Field>
                  <Field label={t("maintenance.library.publicSiteUrl")}>
                    <Input
                      value={source.endpoint.baseUrl}
                      readOnly={readOnly}
                      spellCheck={false}
                      onChange={(event) => patchEndpoint({ baseUrl: event.target.value })}
                    />
                  </Field>
                  <Field label={t("maintenance.library.workUrlTemplate")}>
                    <Input
                      value={source.endpoint.workUrlTemplate}
                      readOnly={readOnly}
                      spellCheck={false}
                      onChange={(event) => patchEndpoint({ workUrlTemplate: event.target.value })}
                    />
                  </Field>
                  <Field label={t("maintenance.library.fallbackUrl")}>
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
            {!dltree && (
              <SettingsDisclosure
                title={t("sourceSetup.networkStorage")}
                description={t("sourceSetup.networkStorageDescription")}
              >
                <div className="grid gap-4 py-4 pl-6 text-sm">
                  <label className="grid gap-1.5">
                    <span className="text-xs font-medium">{t("sourceSetup.userAgent")}</span>
                    <Input
                      className="font-mono text-xs"
                      value={source.config.userAgent ?? ""}
                      readOnly={readOnly}
                      spellCheck={false}
                      autoComplete="off"
                      maxLength={512}
                      onChange={(event) => patch({ config: { ...source.config, userAgent: event.target.value } })}
                    />
                    <span className="text-xs text-muted-foreground">{t("sourceSetup.userAgentHint")}</span>
                  </label>
                  <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0">
                      <div className="font-medium">{t("maintenance.library.restrictOutboundHosts")}</div>
                      <p className="mt-0.5 text-xs leading-5 text-muted-foreground">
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
                              <Badge key={origin} variant="outline" className="max-w-full break-all font-mono text-2xs">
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
                  <label className="grid gap-1.5">
                    <span className="text-xs font-medium">{t("maintenance.library.savePathPreview")}</span>
                    <input
                      className="h-[var(--control-height)] min-w-0 rounded-[var(--control-radius)] border bg-muted px-3 font-mono text-xs text-muted-foreground outline-none"
                      value={savePreview}
                      readOnly
                    />
                    <span className="text-xs text-muted-foreground">
                      {t("maintenance.library.savePathDescription")}
                    </span>
                  </label>
                </div>
              </SettingsDisclosure>
            )}
          </div>
        </div>
      </PresetDialogBody>
      <DialogFooter>
        <Button variant="outline" size="sm" onClick={onClose} disabled={saving}>
          {t("maintenance.cancel")}
        </Button>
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
      </DialogFooter>
    </Dialog>
  );
}

/**
 * The line under the address: its hint until a detection runs, then what the
 * detection found, in the same place so the fields below stay where they are.
 */
function DetectStatus({ id, detect }: { id: string; detect: DetectState }) {
  const { t } = useTranslation();
  if (detect.status === "error") {
    return (
      <div id={id}>
        <FailureNotice size="line" title={t("failure.sourceDetect")} error={detect.error} />
      </div>
    );
  }
  if (detect.status === "detected" || detect.status === "failed") {
    const found = detect.status === "detected";
    const Icon = found ? CheckCircle2 : AlertTriangle;
    return (
      <p id={id} role="status" className="flex items-start gap-1.5 text-xs">
        <Icon
          className={cn("mt-px h-3.5 w-3.5 shrink-0", found ? "text-success-foreground" : "text-warning-foreground")}
          aria-hidden="true"
        />
        <span className="min-w-0">
          <span className={cn("font-medium", found ? "text-success-foreground" : "text-warning-foreground")}>
            {found ? t("sourceSetup.detectedTitle") : t("sourceSetup.notDetectedTitle")}
          </span>{" "}
          <span className={cn("text-muted-foreground", found && "break-all font-mono")}>
            {found ? detect.apiUrl : t("sourceSetup.notDetectedDescription")}
          </span>
        </span>
      </p>
    );
  }
  return (
    <p id={id} role="status" className="text-xs text-muted-foreground">
      {t("sourceSetup.addressHint")}
    </p>
  );
}

/** The server address of an OpenList or DLTree source, which is both its site and its API. */
function ServerAddressField({
  id,
  label,
  placeholder,
  source,
  readOnly,
  onChange,
}: {
  id: string;
  label: string;
  placeholder: string;
  source: FileSource;
  readOnly: boolean;
  onChange: (source: FileSource) => void;
}) {
  return (
    <Field label={label}>
      <Input
        id={id}
        value={source.endpoint.baseUrl}
        readOnly={readOnly}
        inputMode="url"
        spellCheck={false}
        placeholder={placeholder}
        onChange={(event) =>
          onChange({
            ...source,
            endpoint: { ...source.endpoint, baseUrl: event.target.value, apiUrl: event.target.value },
          })
        }
      />
    </Field>
  );
}
