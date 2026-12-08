import { useEffect, useState, useSyncExternalStore, type FormEvent, type ReactNode } from "react";
import {
  apiGet,
  operatorCredentialIsNeeded,
  submitOperatorToken,
  subscribeOperatorCredentialState,
  takeDeniedRequestRetry,
} from "@/lib/api";
import { Logo } from "@/components/Logo";
import { useTranslation } from "react-i18next";
import {
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
} from "@/components/ui";

export function OperatorCredentialGate({ children }: { children: ReactNode }) {
  const needed = useSyncExternalStore(subscribeOperatorCredentialState, operatorCredentialIsNeeded);
  useEffect(() => {
    if (needed) return;
    const retry = takeDeniedRequestRetry();
    if (retry) void apiGet(retry.path).catch(() => {});
  }, [needed]);
  if (needed) return <OperatorSignInPage />;
  return <>{children}</>;
}

function OperatorSignInPage() {
  const { t } = useTranslation();
  const [token, setToken] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (pending) return;
    setPending(true);
    setError(null);
    try {
      await submitOperatorToken(token);
    } catch (reason) {
      setError((reason as Error).message);
      setPending(false);
    }
  };

  return (
    <div className="flex min-h-svh items-center justify-center bg-background p-6 text-foreground">
      <Card size="spacious" className="w-full max-w-sm">
        <CardHeader className="items-center gap-2 text-center">
          <Logo className="h-8 w-8" spin />
          <CardTitle>{t("operator.signInTitle")}</CardTitle>
          <CardDescription>{t("operator.signInDescription")}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={onSubmit} className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="operator-token">{t("operator.tokenLabel")}</Label>
              <Input
                id="operator-token"
                type="password"
                autoComplete="off"
                autoFocus
                value={token}
                variant={error ? "invalid" : "default"}
                onChange={(event) => setToken(event.target.value)}
                placeholder={t("operator.tokenPlaceholder")}
              />
            </div>
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
            <Button type="submit" disabled={pending || !token.trim()}>
              {pending ? t("operator.signingIn") : t("operator.signIn")}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
