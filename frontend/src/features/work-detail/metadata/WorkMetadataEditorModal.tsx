import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  AlignLeft,
  CloudDownload,
  Image,
  Link2,
  ShieldCheck,
  Sparkles,
  Tags,
  Type,
  Users,
  type LucideIcon,
} from "lucide-react";
import { ActionMenu, type ActionMenuItem } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { TabLabel } from "@/components/ui/tab-label";
import { toastFromError, useToast } from "@/components/ui/toast";
import { api, type LibrarySource, type WorkDetail, type WorkMetadataSyncRunResult } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { MetadataEditorCoverSection } from "./MetadataEditorCoverSection";
import { MetadataEditorCreditsSection, useMetadataCreditsEditor } from "./MetadataEditorCreditsSection";
import { MetadataEditorFamilySection } from "./MetadataEditorFamilySection";
import { MetadataEditorSourceSection, type StagedMetadataLink } from "./MetadataEditorSourceSection";
import { MetadataEditorPurchaseBonusSection, type StagedPurchaseBonus } from "./MetadataEditorPurchaseBonusSection";
import { MetadataEditorBundleSection } from "./MetadataEditorBundleSection";
import { bundleMembersChanged, noStagedBundleMembers, type StagedBundleMembers } from "./bundleMembersModel";
import { WorkMetadataTagsSection } from "./WorkMetadataTagsSection";
import { LLMTranslationHistoryPanel } from "./LLMTranslationHistoryPanel";
import { WorkTitleEditor } from "./WorkTitleEditor";
import { MetadataLanguageScopeTabs } from "./MetadataLanguageScopeTabs";
import {
  allMetadataLanguagesScope,
  findMetadataLanguageScope,
  metadataLanguageScopeForVariant,
  metadataLanguageScopes,
} from "./metadataLanguageScope";
import { MetadataPreviewDialog, type MetadataPreviewSelections } from "./MetadataPreviewDialog";
import type { WorkMetadataPreview, WorkMetadataPreviewValues } from "@/lib/api";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import {
  coverFieldStatus,
  metadataEditorInitialState,
  payloadChangesCredits,
  providerCoverSource,
  type CoverChoice,
} from "./metadataEditorModel";
import { changedDescriptions, changedTitles, currentDescriptions, currentTitles } from "./titleEditorModel";
import { WorkDescriptionEditor } from "./WorkDescriptionEditor";
import { WorkAgeRatingEditor } from "./WorkAgeRatingEditor";
import { changedAgeRating, type AgeRatingDraft } from "./ageRatingEditorModel";
import { useWorkCoverCandidates } from "./useMetadataSuggestions";
import { useWorkMetadataTagsEditor } from "./useWorkMetadataTagsEditor";

export type MetadataEditorSection = "title" | "description" | "cover" | "tags" | "credits" | "ageRating" | "source";

const allSections: { id: MetadataEditorSection; icon: LucideIcon }[] = [
  { id: "title", icon: Type },
  { id: "description", icon: AlignLeft },
  { id: "cover", icon: Image },
  { id: "tags", icon: Tags },
  { id: "credits", icon: Users },
  { id: "ageRating", icon: ShieldCheck },
  { id: "source", icon: Link2 },
];

// Only titles, descriptions and tag names are saved per language, so only these sections choose one.
const languageScopedSections: ReadonlySet<MetadataEditorSection> = new Set(["title", "description", "tags"]);
/** Sections whose edits have a consequence the fields cannot show, such as surviving a refresh. */
const describedSections: ReadonlySet<MetadataEditorSection> = new Set([
  "title",
  "description",
  "tags",
  "credits",
  "ageRating",
]);

/**
 * Edits one work's manual metadata. Every change, including reverts and the
 * metadata link, stays a draft until Save applies them together, so moving
 * between sections never loses or half-applies an edit.
 */
export function WorkMetadataEditorModal({
  work,
  sources = [],
  selectedMetadataVariantKey,
  readOnly = false,
  canSyncMetadata = false,
  initialSection = "title",
  refreshActions,
  onClose,
  onSaved,
  onLinkChanged,
  onTranslateWithAI,
}: {
  work: WorkDetail;
  sources?: LibrarySource[];
  selectedMetadataVariantKey?: string;
  readOnly?: boolean;
  canSyncMetadata?: boolean;
  initialSection?: MetadataEditorSection;
  refreshActions?: ReactNode;
  onClose: () => void;
  onSaved: () => void;
  /** A metadata link or purchase bonus change, with the refresh it queued. */
  onLinkChanged: (result: { sync?: WorkMetadataSyncRunResult }) => void;
  /** Closes the editor and opens Translate with AI; absent where translation is unavailable. */
  onTranslateWithAI?: () => void;
}) {
  const { t } = useTranslation();
  const sheet = useMobileNavigationLayout();
  const toast = useToast();
  // A custom work has no provider product to link, bundle, or fetch from.
  const sections = work.customWork ? allSections.filter((item) => item.id !== "source") : allSections;
  const [section, setSection] = useState(work.customWork && initialSection === "source" ? "title" : initialSection);
  const scopes = metadataLanguageScopes(work, selectedMetadataVariantKey);
  const [languageScopeKey, setLanguageScopeKey] = useState(() => {
    // A caller only supplies `selectedMetadataVariantKey` when the editor is
    // opened from a particular metadata presentation. The standalone
    // maintenance editor should start with every language visible, even when
    // the work has a default provider variant.
    const preferredKey = selectedMetadataVariantKey?.trim();
    const selected = preferredKey ? metadataLanguageScopeForVariant(scopes, preferredKey) : undefined;
    return (selected ?? allMetadataLanguagesScope).key;
  });
  const languageScope = findMetadataLanguageScope(scopes, languageScopeKey) ?? allMetadataLanguagesScope;
  const [initialState] = useState(() => metadataEditorInitialState(work));
  const manual = initialState.manual;
  const [titleDrafts, setTitleDrafts] = useState<Record<string, string>>({});
  const [descriptionDrafts, setDescriptionDrafts] = useState<Record<string, string>>({});
  const [ageRatingDraft, setAgeRatingDraft] = useState<AgeRatingDraft>();
  const credits = useMetadataCreditsEditor(initialState);
  const tagEditor = useWorkMetadataTagsEditor(work.id);
  const coverState = useWorkCoverCandidates(work.id);
  const [coverReverted, setCoverReverted] = useState(false);
  const [stagedLink, setStagedLink] = useState<StagedMetadataLink>(null);
  const [stagedBonus, setStagedBonus] = useState<StagedPurchaseBonus>(null);
  const [stagedBundle, setStagedBundle] = useState<StagedBundleMembers>(noStagedBundleMembers);
  const [saving, setSaving] = useState(false);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);
  // Text typed but not yet added, such as a tag search or a credit name, changes no section.
  const [typed, setTyped] = useState(false);
  const tabRefs = useRef<Partial<Record<MetadataEditorSection, HTMLButtonElement | null>>>({});

  const titles = changedTitles(titleDrafts, manual, currentTitles(work));
  const descriptions = changedDescriptions(
    descriptionDrafts,
    manual,
    currentDescriptions(work, selectedMetadataVariantKey ?? ""),
  );
  const providerAgeRating = work.providerAgeRating;
  const ageRating = changedAgeRating(ageRatingDraft, manual.ageRating, providerAgeRating);
  const coverChanged = coverState.selectedCoverId !== coverState.initialCoverId;
  const coverChoice: CoverChoice = coverReverted
    ? "provider"
    : (coverState.selectedCoverId ?? (manual.cover ? "manual" : "provider"));
  // Choosing the original cover over a saved manual cover stages its removal.
  const selectCover = (choice: CoverChoice) => {
    coverState.setSelectedCoverId(typeof choice === "number" ? choice : null);
    setCoverReverted(choice === "provider" && Boolean(manual.cover));
  };
  const changed: Record<MetadataEditorSection, boolean> = {
    title: Object.keys(titles).length > 0,
    description: Object.keys(descriptions).length > 0,
    ageRating: ageRating !== undefined,
    cover: coverChanged || coverReverted,
    tags: tagEditor.changed,
    credits: payloadChangesCredits(credits.payload),
    source: stagedLink !== null || stagedBonus !== null || bundleMembersChanged(stagedBundle),
  };
  const changedSections = sections.filter((item) => changed[item.id]);
  const dirty = changedSections.length > 0;

  const requestClose = () => {
    if (saving) return;
    if (dirty && !readOnly) setConfirmingDiscard(true);
    else onClose();
  };

  const save = async () => {
    if (!dirty || saving || readOnly) return;
    setSaving(true);
    setConfirmingDiscard(false);
    // Reload the caller after a partial failure so it shows what did save.
    let applied = false;
    try {
      const payload = { ...credits.payload };
      if (Object.keys(titles).length) payload.titles = titles;
      if (Object.keys(descriptions).length) payload.descriptions = descriptions;
      if (ageRating !== undefined) payload.ageRating = ageRating;
      if (Object.keys(payload).length) {
        await api.updateWorkManualOverrides(work.id, payload);
        applied = true;
      }
      if (changed.tags) {
        await tagEditor.save();
        applied = true;
      }
      if (coverChanged && coverState.selectedCoverId !== null) {
        await api.setWorkCoverOverride(work.id, coverState.selectedCoverId);
        applied = true;
      } else if (coverReverted) {
        await api.deleteWorkManualOverride(work.id, "cover");
        applied = true;
      }
      // Removals first, so a bundle at its member limit can take a replacement.
      for (const code of stagedBundle.remove) {
        await api.removeWorkBundleMember(work.id, code);
        applied = true;
      }
      for (const code of stagedBundle.add) {
        await api.addWorkBundleMember(work.id, code);
        applied = true;
      }
      const linkMessages: string[] = [];
      let linkSync: WorkMetadataSyncRunResult | undefined;
      let linkChanged = false;
      if (stagedLink) {
        const linkResult =
          stagedLink.action === "link"
            ? await api.setWorkMetadataLink(work.id, stagedLink.code)
            : await api.deleteWorkMetadataLink(work.id);
        applied = true;
        linkChanged = true;
        linkSync = linkResult.sync;
        const refreshing = Boolean(linkResult.sync && linkResult.sync.runId > 0);
        linkMessages.push(
          stagedLink.action === "unlink"
            ? t("libraryDetail.metadataLinkRemoved")
            : t(refreshing ? "libraryDetail.metadataLinkSavedRefreshing" : "libraryDetail.metadataLinkSaved", {
                code: linkResult.link?.sourceCode ?? "",
              }),
        );
      }
      if (stagedBonus) {
        const bonusResult =
          stagedBonus.action === "link"
            ? await api.setWorkPurchaseBonus(work.id, stagedBonus.code)
            : await api.deleteWorkPurchaseBonus(work.id);
        applied = true;
        linkChanged = true;
        if (bonusResult.sync && bonusResult.sync.runId > 0) linkSync = bonusResult.sync;
        linkMessages.push(
          stagedBonus.action === "unlink"
            ? t("metadataEditor.purchaseBonus.removed")
            : t("metadataEditor.purchaseBonus.saved", {
                code: bonusResult.purchaseBonus?.parentCode ?? stagedBonus.code,
              }),
        );
      }
      if (linkChanged) {
        toast.success(linkMessages.join(" "));
        onLinkChanged({ sync: linkSync });
      } else {
        toast.success(t("libraryDetail.metadataOverridesSaved"));
        onSaved();
      }
      onClose();
    } catch (error) {
      toast.notify(toastFromError(error, t("libraryDetail.metadataOverridesSaveFailed")));
      if (applied) onSaved();
    } finally {
      setSaving(false);
    }
  };

  const applyPreview = async (
    preview: WorkMetadataPreview,
    expected: WorkMetadataPreviewValues,
    selections: MetadataPreviewSelections,
  ) => {
    await api.applyWorkMetadataPreview(work.id, {
      previewId: preview.previewId,
      baseUpdatedAt: preview.baseUpdatedAt,
      selections,
      values: expected,
      currentTags: preview.current.tagItems ?? [],
      fetchedTags: preview.fetched.tagItems ?? [],
    });
    toast.success(t("metadataEditor.previewSaved"));
    onSaved();
  };

  const onTabKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[event.key];
    const edge = { Home: 0, End: sections.length - 1 }[event.key];
    if (step === undefined && edge === undefined) return;
    event.preventDefault();
    const index = sections.findIndex((item) => item.id === section);
    const next = sections[edge ?? (index + (step ?? 0) + sections.length) % sections.length].id;
    setSection(next);
    tabRefs.current[next]?.focus();
  };

  const sectionLabel = (id: MetadataEditorSection) => t(`metadataEditor.sections.${id}`);

  const moreActions: ActionMenuItem[] = [];
  if (canSyncMetadata && !readOnly && !work.customWork)
    moreActions.push({
      key: "fetch",
      label: t("metadataEditor.fetchForEdit"),
      icon: <CloudDownload className="h-4 w-4" />,
      onSelect: () => setPreviewOpen(true),
    });
  if (onTranslateWithAI && !readOnly)
    moreActions.push({
      key: "translate",
      label: t("aiTranslation.title"),
      icon: <Sparkles className="h-4 w-4" />,
      // Translations are reviewed against saved values, so unsaved edits come first.
      disabled: dirty || saving,
      hint: dirty ? t("metadataEditor.translateNeedsSave") : undefined,
      onSelect: () => {
        onClose();
        onTranslateWithAI();
      },
    });

  return (
    <>
      <Dialog
        onClose={requestClose}
        size="2xl"
        dismissible={!saving && (readOnly || (!dirty && !typed))}
        marker="work-metadata-editor"
        className="h-[var(--dialog-max-height)] max-w-5xl sm:h-[min(48rem,var(--dialog-max-height))]"
      >
        <DialogHeader
          title={t("libraryDetail.editMetadata")}
          description={
            <span className="flex min-w-0 items-baseline gap-2">
              <span className="shrink-0 font-mono text-xs">{work.primaryCode}</span>
              <span className="truncate">{work.title}</span>
            </span>
          }
          onClose={saving ? undefined : requestClose}
          closeLabel={t("content.close")}
        />
        <div
          className="flex min-h-0 flex-1 flex-col sm:flex-row"
          onInput={() => setTyped(true)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
              event.preventDefault();
              void save();
            }
          }}
        >
          <div
            role="tablist"
            aria-label={t("metadataEditor.sectionsLabel")}
            className="app-scrollbar flex shrink-0 gap-1 overflow-x-auto overflow-y-hidden border-b px-3 py-2 sm:w-48 sm:flex-col sm:overflow-visible sm:border-b-0 sm:border-r sm:px-2 sm:py-3"
          >
            {sections.map(({ id, icon: Icon }) => {
              const selected = section === id;
              return (
                <button
                  key={id}
                  ref={(element) => {
                    tabRefs.current[id] = element;
                  }}
                  type="button"
                  role="tab"
                  id={`metadata-editor-tab-${id}`}
                  aria-selected={selected}
                  aria-controls="metadata-editor-panel"
                  tabIndex={selected ? 0 : -1}
                  className={cn(
                    "relative flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                    selected
                      ? "bg-secondary font-medium text-secondary-foreground"
                      : "text-muted-foreground hover:bg-muted hover:text-foreground",
                  )}
                  onClick={() => setSection(id)}
                  onKeyDown={onTabKeyDown}
                >
                  <Icon className="h-4 w-4 shrink-0" />
                  <TabLabel label={sectionLabel(id)} className="whitespace-nowrap sm:flex-1 sm:items-start" />
                  {changed[id] && (
                    <span className="h-2 w-2 shrink-0 rounded-full bg-primary">
                      <span className="sr-only">{t("metadataEditor.unsavedMarker")}</span>
                    </span>
                  )}
                </button>
              );
            })}
          </div>
          <DialogBody
            id="metadata-editor-panel"
            role="tabpanel"
            aria-labelledby={`metadata-editor-tab-${section}`}
            className="sm:px-6 sm:py-5"
          >
            {languageScopedSections.has(section) && (
              <MetadataLanguageScopeTabs scopes={scopes} selected={languageScope.key} onSelect={setLanguageScopeKey} />
            )}
            {/* Demo opens the editor for inspection; every field stays visible but cannot be changed. */}
            <fieldset disabled={readOnly || saving} className="m-0 min-w-0 space-y-5 border-0 p-0">
              {describedSections.has(section) && (
                <p className="text-sm text-muted-foreground">{t(`metadataEditor.descriptions.${section}`)}</p>
              )}
              {section === "title" && (
                <WorkTitleEditor
                  work={work}
                  selectedMetadataVariantKey={selectedMetadataVariantKey}
                  languageScope={languageScope}
                  drafts={titleDrafts}
                  onDraft={(language, title) => setTitleDrafts((current) => ({ ...current, [language]: title }))}
                />
              )}
              {section === "title" && (
                <LLMTranslationHistoryPanel workId={work.id} field="title" readOnly={readOnly} onChanged={onSaved} />
              )}
              {section === "description" && (
                <WorkDescriptionEditor
                  work={work}
                  selectedMetadataVariantKey={selectedMetadataVariantKey}
                  languageScope={languageScope}
                  drafts={descriptionDrafts}
                  onDraft={(language, text) => setDescriptionDrafts((current) => ({ ...current, [language]: text }))}
                />
              )}
              {section === "description" && (
                <LLMTranslationHistoryPanel
                  workId={work.id}
                  field="description"
                  readOnly={readOnly}
                  onChanged={onSaved}
                />
              )}
              {section === "ageRating" && (
                <WorkAgeRatingEditor
                  own={manual.ageRating}
                  provider={providerAgeRating}
                  draft={ageRatingDraft}
                  onDraft={setAgeRatingDraft}
                />
              )}
              {section === "cover" && (
                <MetadataEditorCoverSection
                  manualCover={manual.cover}
                  providerCoverUrl={coverState.providerCoverUrl}
                  providerSource={providerCoverSource(work.metadataSync)}
                  customWork={Boolean(work.customWork)}
                  candidates={coverState.coverCandidates}
                  selected={coverChoice}
                  status={coverFieldStatus({
                    manualCover: manual.cover,
                    selectedCoverId: coverState.selectedCoverId,
                    initialCoverId: coverState.initialCoverId,
                    reverted: coverReverted,
                  })}
                  loading={coverState.loadingCovers}
                  loadError={coverState.coversError}
                  onReload={coverState.retryCovers}
                  onSelect={selectCover}
                />
              )}
              {section === "tags" && <WorkMetadataTagsSection editor={tagEditor} languageScope={languageScope} />}
              {section === "credits" && <MetadataEditorCreditsSection editor={credits} />}
              {section === "source" && (
                <div className="space-y-4">
                  <MetadataEditorSourceSection
                    link={work.metadataLink}
                    primaryCode={work.primaryCode}
                    staged={stagedLink}
                    onStage={setStagedLink}
                  />
                  <MetadataEditorPurchaseBonusSection
                    bonus={work.purchaseBonus}
                    primaryCode={work.primaryCode}
                    staged={stagedBonus}
                    onStage={setStagedBonus}
                  />
                  <MetadataEditorBundleSection
                    workId={work.id}
                    primaryCode={work.primaryCode}
                    members={work.bundleMembers ?? []}
                    staged={stagedBundle}
                    readOnly={readOnly}
                    onStage={setStagedBundle}
                  />
                  <MetadataEditorFamilySection work={work} />
                </div>
              )}
            </fieldset>
          </DialogBody>
        </div>
        <DialogFooter className="justify-between">
          {confirmingDiscard ? (
            <>
              <span role="alert" className="min-w-0 text-sm font-medium">
                {t("metadataEditor.discardPrompt")}
              </span>
              <div className="flex gap-2">
                <Button variant="outline" size="sm" onClick={() => setConfirmingDiscard(false)}>
                  {t("metadataEditor.keepEditing")}
                </Button>
                <Button variant="destructive" size="sm" onClick={onClose}>
                  {t("metadataEditor.discard")}
                </Button>
              </div>
            </>
          ) : (
            <>
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                {refreshActions}
                <ActionMenu
                  sheet={sheet}
                  label={t("metadataEditor.moreActions")}
                  buttonLabel={t("metadataEditor.more")}
                  items={moreActions}
                  triggerClassName="h-11 w-11 sm:h-[var(--control-height-sm)] sm:w-auto sm:px-[var(--control-padding-sm-x)] sm:text-xs"
                  buttonLabelClassName="hidden sm:inline"
                  align="start"
                />
              </div>
              <span
                className={cn(
                  "min-w-0 truncate text-xs text-muted-foreground",
                  (refreshActions || moreActions.length > 0) &&
                    "order-last basis-full sm:order-none sm:basis-auto sm:flex-1",
                )}
                aria-live="polite"
              >
                {dirty &&
                  t("metadataEditor.unsavedSections", {
                    sections: changedSections.map((item) => sectionLabel(item.id)).join(" · "),
                  })}
              </span>
              <div className="ml-auto flex gap-2">
                <Button variant="outline" size="sm" disabled={saving} onClick={requestClose}>
                  {t("content.cancel")}
                </Button>
                <Button
                  size="sm"
                  disabled={readOnly || saving || !dirty}
                  title={t("metadataEditor.saveShortcut")}
                  onClick={() => void save()}
                >
                  {saving ? t("common.saving") : t("content.save")}
                </Button>
              </div>
            </>
          )}
        </DialogFooter>
      </Dialog>
      {/* A sibling, not a child: the editor panel clips and sizes anything rendered inside it. */}
      <MetadataPreviewDialog
        work={work}
        sources={sources}
        open={previewOpen}
        readOnly={readOnly || !canSyncMetadata || Boolean(work.customWork)}
        onClose={() => setPreviewOpen(false)}
        onApply={applyPreview}
      />
    </>
  );
}
