import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Input, Label } from "@/components/ui";
import { ControlSelect } from "./LaunchControlSelect";

export function SandboxNetworkControl({
  engineLabel,
  sandboxNetwork,
  setSandboxNetwork,
  setSandboxVPNTun,
  setPreflight,
}: {
  engineLabel: string;
  sandboxNetwork: string;
  setSandboxNetwork: (value: string) => void;
  setSandboxVPNTun: (value: boolean) => void;
  setPreflight: (value: null) => void;
}) {
  const { t } = useTranslation();
  const [customNetworkEditing, setCustomNetworkEditing] = useState(false);
  const customNetworkSelected = sandboxNetwork !== "" && sandboxNetwork !== "host_proxy_only";
  const customNetwork = customNetworkEditing || customNetworkSelected;
  return (
    <div>
      <Label htmlFor="launch-sandbox-network">{engineLabel === "podman" ? t("launch.podmanNetwork") : t("launch.dockerNetwork")}</Label>
      <ControlSelect
        id="launch-sandbox-network"
        name="sandbox_network"
        value={customNetwork ? "custom" : sandboxNetwork}
        onChange={(event) => {
          const next = event.target.value;
          if (next === "custom") {
            setCustomNetworkEditing(true);
            setSandboxNetwork("");
          } else {
            setCustomNetworkEditing(false);
            setSandboxNetwork(next);
          }
          if (next === "host_proxy_only") setSandboxVPNTun(false);
          setPreflight(null);
        }}
      >
        <option value="">{t("launch.defaultBridge")}</option>
        <option value="host_proxy_only">{t("launch.hostProxyOnly")}</option>
        <option value="custom">{t("launch.customNetwork")}</option>
      </ControlSelect>
      {customNetwork && (
        <Input
          className="mt-2"
          aria-label={engineLabel === "podman" ? t("launch.customPodmanNetwork") : t("launch.customDockerNetwork")}
          required
          value={sandboxNetwork}
          placeholder={t("launch.customNetworkPlaceholder")}
          onChange={(event) => {
            setSandboxNetwork(event.target.value.trim());
            setPreflight(null);
          }}
        />
      )}
    </div>
  );
}
