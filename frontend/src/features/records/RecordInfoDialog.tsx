import { Check, Copy } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Dialog, DialogBody, DialogHeader } from "@/components/ui/dialog";
import { useToast } from "@/components/ui/toast";
import type { RecordAsset, RecordFolder } from "@/lib/api";
import { copyText } from "@/lib/clipboard";

import { fileTypeLabel, formatFileSize, formatPlaybackTime } from "./recordsModel";

/** A Record file or folder whose details are open. */
export type RecordInfoTarget = { kind: "file"; asset: RecordAsset } | { kind: "folder"; folder: RecordFolder };

/**
 * The details of one Record file or folder: its whole name and its path
 * inside the record root, each with a copy button, and what the listing
 * knows about it. Lists and tiles cut long names short; this is where a name
 * reads in full.
 */
export function RecordInfoDialog({ target, onClose }: { target: RecordInfoTarget; onClose: () => void }) {
  const { t } = useTranslation();
  const name = target.kind === "folder" ? target.folder.name : target.asset.name;
  const path = (target.kind === "folder" ? target.folder.relativePath : target.asset.relativePath) || name;
  const facts: { key: string; label: string; value: string }[] = [];
  if (target.kind === "folder") {
    const { folder } = target;
    facts.push(
      { key: "folders", label: t("records.info.folders"), value: String(folder.childCount) },
      { key: "files", label: t("records.info.files"), value: String(folder.assetCount) },
    );
  } else {
    const { asset } = target;
    const type = fileTypeLabel(asset.name);
    if (type) facts.push({ key: "type", label: t("records.info.type"), value: type });
    if (asset.sizeBytes !== undefined)
      facts.push({ key: "size", label: t("records.info.size"), value: formatFileSize(asset.sizeBytes) });
    if (asset.durationSeconds)
      facts.push({ key: "length", label: t("records.info.length"), value: formatPlaybackTime(asset.durationSeconds) });
    if (asset.width && asset.height)
      facts.push({ key: "dimensions", label: t("records.info.dimensions"), value: `${asset.width} × ${asset.height}` });
    if (asset.subtitle) facts.push({ key: "subtitle", label: t("records.info.subtitle"), value: asset.subtitle.name });
  }
  return (
    <Dialog onClose={onClose} layer="overlay-nested" size="lg">
      <DialogHeader title={t("records.info.title")} onClose={onClose} closeLabel={t("common.close")} />
      <DialogBody>
        <div className="space-y-4 text-sm">
          <dl className="space-y-4">
            <CopyableFact label={t("records.info.name")} value={name} copyLabel={t("records.info.copyName")} emphasis />
            <CopyableFact label={t("records.info.path")} value={path} copyLabel={t("records.info.copyPath")} />
          </dl>
          {facts.length > 0 && (
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2 border-t pt-4">
              {facts.map((fact) => (
                <div key={fact.key} className="contents">
                  <dt className="text-muted-foreground">{fact.label}</dt>
                  <dd className="min-w-0 break-words tabular-nums [overflow-wrap:anywhere]">{fact.value}</dd>
                </div>
              ))}
            </dl>
          )}
        </div>
      </DialogBody>
    </Dialog>
  );
}

/** A name or path in full, selectable, with a button that copies it. */
function CopyableFact({
  label,
  value,
  copyLabel,
  emphasis = false,
}: {
  label: string;
  value: string;
  copyLabel: string;
  emphasis?: boolean;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1500);
    return () => window.clearTimeout(timer);
  }, [copied]);
  const copy = async () => {
    try {
      await copyText(value);
      setCopied(true);
    } catch {
      toast.error(t("records.info.copyFailed"));
    }
  };
  return (
    <div className="space-y-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="flex items-start gap-2">
        <span
          className={
            emphasis
              ? "min-w-0 flex-1 select-text break-words text-base font-medium leading-snug [overflow-wrap:anywhere]"
              : "min-w-0 flex-1 select-text break-words font-mono text-xs leading-5 text-muted-foreground [overflow-wrap:anywhere]"
          }
        >
          {value}
        </span>
        <button
          type="button"
          className="-mt-1 inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          aria-label={copied ? t("records.info.copied") : copyLabel}
          title={copied ? t("records.info.copied") : copyLabel}
          onClick={() => void copy()}
        >
          {copied ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
        </button>
      </dd>
    </div>
  );
}
