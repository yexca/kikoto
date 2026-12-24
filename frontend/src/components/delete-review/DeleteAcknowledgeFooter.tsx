import { Trash2 } from "lucide-react";
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { DialogFooter } from "@/components/ui/dialog";

/**
 * The end of a dialog that deletes for good: a checkbox that accepts what is
 * lost, above the destructive action it turns on. A deletion is one
 * decision, so nothing asks again after it.
 */
export function DeleteAcknowledgeFooter({
  acknowledgement,
  scope = "",
  confirmLabel,
  ready = true,
  deleting,
  onCancel,
  onConfirm,
}: {
  /** What the checkbox accepts; by default that the deletion cannot be undone. */
  acknowledgement?: string;
  /** What is deleted, when the dialog offers a choice: accepting one scope does not accept another. */
  scope?: string;
  confirmLabel: string;
  /** Off while the dialog still finds out what the deletion loses. */
  ready?: boolean;
  deleting: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [acceptedScope, setAcceptedScope] = useState<string | null>(null);
  const accepted = ready && acceptedScope === scope;
  return (
    <DialogFooter className="gap-x-3">
      <div className="flex min-h-9 w-full min-w-0 items-center gap-2.5 text-sm">
        <Checkbox
          id={id}
          className="touch-target"
          checked={accepted}
          disabled={!ready || deleting}
          onCheckedChange={(checked) => setAcceptedScope(checked ? scope : null)}
        />
        <label htmlFor={id} className="min-w-0 cursor-pointer">
          {acknowledgement ?? t("libraryDetail.deleteAcknowledge")}
        </label>
      </div>
      <Button variant="outline" onClick={onCancel} disabled={deleting}>
        {t("content.cancel")}
      </Button>
      <Button variant="destructive" onClick={onConfirm} disabled={!accepted || deleting}>
        <Trash2 className="h-4 w-4" aria-hidden="true" />
        {deleting ? t("sources.refreshing") : confirmLabel}
      </Button>
    </DialogFooter>
  );
}
