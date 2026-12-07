import type { PreflightResult } from "@/lib/api";
import { Card } from "@/components/ui";
import { CheckCircle2, XCircle } from "lucide-react";
import { SANDBOX_PREFLIGHT_CHECKS, preflightCheckLabel, formatAPIKeyStatus, formatPreflightDetail } from "./launchPreflight";
import { useTranslation } from "react-i18next";

export function PreflightCheckRow({ check }: { check: PreflightResult["checks"][number] }) {
  const { t } = useTranslation();
  const label = t(`launch.preflightCheck.${check.name}`, { defaultValue: preflightCheckLabel(check.name) });
  return (
    <div className="flex items-start gap-2 text-sm" data-preflight-check={check.name}>
      {check.status === "pass" ? (
        <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
      ) : (
        <XCircle className="mt-0.5 h-4 w-4 shrink-0 text-destructive" aria-hidden="true" />
      )}
      <div className="min-w-0">
        <span className="font-medium">{label}</span>
        {check.detail && (
          <span className="text-muted-foreground">
            : <span className={SANDBOX_PREFLIGHT_CHECKS.has(check.name) ? "break-all font-mono text-xs" : undefined}>{formatPreflightDetail(check.name, check.detail, t)}</span>
          </span>
        )}
      </div>
    </div>
  );
}

export function PreflightCard({ preflight }: { preflight: PreflightResult }) {
  const { t } = useTranslation();
  const sandboxChecks = preflight.checks.filter((check) => SANDBOX_PREFLIGHT_CHECKS.has(check.name));
  const otherChecks = preflight.checks.filter((check) => !SANDBOX_PREFLIGHT_CHECKS.has(check.name));

  return (
    <Card
      className={preflight.pass ? "border-emerald-500/40 bg-emerald-500/5 p-3" : "border-destructive/40 bg-destructive/5 p-3"}
      aria-label={preflight.pass ? t("launch.preflightPassed") : t("launch.preflightFailed")}
    >
      <div className="space-y-2">
        {otherChecks.map((check) => (
          <PreflightCheckRow key={check.name} check={check} />
        ))}
      </div>
      {sandboxChecks.length > 0 && (
        <div className="mt-3 border-t border-border/60 pt-3" data-preflight-section="sandbox-environment">
          <p className="mb-2 text-sm font-medium">{t("launch.containerEnvironment")}</p>
          <div className="space-y-2 rounded-lg border border-border/60 bg-background/50 p-2">
            {sandboxChecks.map((check) => (
              <PreflightCheckRow key={check.name} check={check} />
            ))}
          </div>
        </div>
      )}
      {preflight.model_provider && (
        <div className="mt-3 border-t border-border/60 pt-3">
          <p className="mb-2 text-sm font-medium">{t("launch.modelProvider")}</p>
          <div className="rounded-lg border border-border/60 bg-background/50 p-2 text-sm space-y-1">
            <div className="font-medium">{preflight.model_provider.model_provider_name || preflight.model_provider.model_provider_id}</div>
            <div className="font-mono text-xs text-muted-foreground">{preflight.model_provider.model} via {preflight.model_provider.protocol}</div>
            <div className="text-xs text-muted-foreground">{preflight.model_provider.endpoint_base_url ?? preflight.model_provider.base_url}</div>
            <div className="font-mono text-xs text-muted-foreground">{t("launch.apiKey", { status: formatAPIKeyStatus(preflight.model_provider) === "not configured" ? t("launch.notConfigured") : formatAPIKeyStatus(preflight.model_provider) })}</div>
          </div>
        </div>
      )}
      {preflight.codex_multi_agent && (
        <div className="mt-3 border-t border-border/60 pt-3" data-preflight-section="codex-multi-agent">
          <p className="mb-2 text-sm font-medium">{t("launch.codexMultiAgentTools")}</p>
          <div className="rounded-lg border border-border/60 bg-background/50 p-2 text-xs space-y-1">
            <div className="text-sm">
              {preflight.codex_multi_agent.state === "on" && t("launch.spawnOn")}
              {preflight.codex_multi_agent.state === "off" && t("launch.spawnOff")}
              {preflight.codex_multi_agent.state === "inherit" && t("launch.spawnInherit")}
            </div>
            {preflight.codex_multi_agent.state === "on" && (
              <div className="font-mono text-muted-foreground">
                {[
                  preflight.codex_multi_agent.max_concurrent_threads_per_session
                    ? t("launch.maxThreads", { count: preflight.codex_multi_agent.max_concurrent_threads_per_session })
                    : null,
                  preflight.codex_multi_agent.max_depth ? t("launch.maxDepth", { count: preflight.codex_multi_agent.max_depth }) : null,
                ]
                  .filter(Boolean)
                  .join(" · ") || t("launch.codexDefaultCaps")}
              </div>
            )}
            <p className="text-muted-foreground">{t("launch.spawnSchedulingHelp")}</p>
          </div>
        </div>
      )}
      {preflight.runtime_extensions && preflight.runtime_extensions.length > 0 && (
        <div className="mt-3 border-t border-border/60 pt-3">
          <p className="mb-2 text-sm font-medium">{t("launch.runtimeExtensions")}</p>
          <div className="space-y-2">{preflight.runtime_extensions.map((extension) => <div key={extension.id} className="rounded-lg border border-border/60 bg-background/50 p-2 text-sm"><div className="font-medium">{extension.name || extension.id}</div><div className="font-mono text-xs text-muted-foreground">{extension.id}</div>{extension.source === "catalog" && extension.install_ref && <div className="text-xs text-muted-foreground">{t("launch.installRef", { ref: extension.install_ref })}</div>}</div>)}</div>
        </div>
      )}
      {preflight.skills && preflight.skills.length > 0 && (
        <div className="mt-3 border-t border-border/60 pt-3">
          <p className="mb-2 text-sm font-medium">{t("launch.enabledSkills")}</p>
          <div className="max-h-60 space-y-2 overflow-y-auto overscroll-y-contain pr-1">{preflight.skills.map((skill) => <div key={skill.id} className="rounded-lg border border-border/60 bg-background/50 p-2 text-sm"><div className="font-medium">{skill.name || skill.id}</div><div className="font-mono text-xs text-muted-foreground">{skill.id}</div></div>)}</div>
        </div>
      )}
    </Card>
  );
}
