import { Lock, LogIn } from "lucide-react";
import { FormEvent, useState } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Field } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { useAuth } from "@/auth/AuthProvider";
import { UiLanguageSelect } from "@/components/UiLanguageSelect";
import { ApiError } from "@/lib/api";
import { leaveStoredServer } from "@/lib/serverChange";
import { getStoredServerURL, isNativeApp } from "@/lib/serverConfig";

export function LoginPage({ embedded = false, onSuccess }: { embedded?: boolean; onSuccess?: () => void }) {
  const auth = useAuth();
  const { t } = useTranslation();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [failure, setFailure] = useState<{ title: string; error?: unknown } | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const mobileServerURL = isNativeApp() ? getStoredServerURL() : "";

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setFailure(null);
    setIsSubmitting(true);
    try {
      await auth.login(username, password);
      onSuccess?.();
    } catch (err) {
      setFailure(
        err instanceof ApiError && err.status === 401
          ? { title: t("login.invalidCredentials") }
          : err instanceof ApiError && err.status === 429
            ? { title: t("login.tooManyAttempts") }
            : { title: t("login.failed"), error: err },
      );
    } finally {
      setIsSubmitting(false);
    }
  };

  const content = (
    <Card className="w-full max-w-sm">
      <CardContent className="space-y-5 p-6">
        <div>
          <div className="mb-3 flex items-center justify-between gap-3">
            <div className="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-secondary text-secondary-foreground">
              <Lock className="h-5 w-5" />
            </div>
            {!embedded && <UiLanguageSelect className="w-auto" />}
          </div>
          <h1 className="text-xl font-semibold">{t("login.title")}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t("login.subtitle")}</p>
          {mobileServerURL && <p className="mt-2 truncate text-xs text-muted-foreground">{mobileServerURL}</p>}
        </div>

        <form className="space-y-3" onSubmit={submit}>
          <Field label={t("login.username")} className="font-medium">
            <Input
              name="username"
              value={username}
              onChange={(event) => setUsername(event.target.value)}
              autoComplete="username"
            />
          </Field>
          <Field label={t("login.password")} className="font-medium">
            <Input
              name="password"
              type="password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              autoComplete="current-password"
            />
          </Field>
          {failure && <FailureNotice size="line" title={failure.title} error={failure.error} />}
          <Button className="w-full" disabled={isSubmitting}>
            <LogIn className="h-4 w-4" />
            {isSubmitting ? t("login.signingIn") : t("account.signIn")}
          </Button>
          {mobileServerURL && (
            <Button
              type="button"
              className="w-full"
              variant="ghost"
              onClick={() => {
                setFailure(null);
                setIsSubmitting(true);
                void leaveStoredServer()
                  .then(() => window.location.reload())
                  .catch(() => {
                    setFailure({ title: t("serverGate.settingsUnavailable") });
                    setIsSubmitting(false);
                  });
              }}
            >
              {t("login.changeServer")}
            </Button>
          )}
        </form>
      </CardContent>
    </Card>
  );

  if (embedded) return content;

  return <main className="grid min-h-screen place-items-center bg-background px-4">{content}</main>;
}
