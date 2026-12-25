import { ArrowLeft } from "lucide-react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";

/** Shown when a work could not be loaded for a reason other than not existing. */
export function WorkLoadFailed({
  code,
  error,
  onBack,
  onRetry,
}: {
  code: string;
  error: unknown;
  onBack: () => void;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  return (
    <FailureNotice
      className="min-h-[50vh]"
      title={<h2>{t("failure.work", { code })}</h2>}
      error={error}
      onRetry={onRetry}
      action={
        <Button size="sm" variant="outline" onClick={onBack}>
          <ArrowLeft className="h-4 w-4" aria-hidden="true" /> {t("notFound.back")}
        </Button>
      }
    />
  );
}
