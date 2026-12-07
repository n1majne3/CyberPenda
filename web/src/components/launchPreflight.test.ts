import { describe, expect, it } from "vitest";
import i18n from "@/lib/i18n";
import { formatPreflightDetail } from "./launchPreflight";

describe("formatPreflightDetail", () => {
  it("keeps recognized English preflight details unchanged", () => {
    expect(formatPreflightDetail("skills", "1 enabled skill(s)", i18n.t)).toBe("1 enabled skill(s)");
    expect(formatPreflightDetail("runtime_extensions", "no enabled runtime extensions", i18n.t)).toBe("no enabled runtime extensions");
    expect(formatPreflightDetail("container_engine", "selected docker — OrbStack via docker", i18n.t)).toBe("selected docker — OrbStack via docker");
    expect(formatPreflightDetail("container_engines", "docker: OrbStack via docker; podman: unavailable", i18n.t)).toBe("docker: OrbStack via docker; podman: unavailable");
  });

  it("localizes recognized dynamic preflight details in Chinese", async () => {
    await i18n.changeLanguage("zh-CN");
    expect(formatPreflightDetail("skills", "1 enabled skill(s)", i18n.t)).toBe("已启用 1 个技能");
    expect(formatPreflightDetail("runtime_extensions", "no enabled runtime extensions", i18n.t)).toBe("没有启用的运行时扩展");
    expect(formatPreflightDetail("model_provider", "model provider API key environment variable MIMO_API_KEY is not configured", i18n.t)).toBe("未配置模型提供商 API 密钥环境变量 MIMO_API_KEY");
    expect(formatPreflightDetail("container_engine", "selected docker — Docker via docker", i18n.t)).toBe("已选择 docker — Docker（通过 docker）");
    expect(formatPreflightDetail("container_engines", "docker: Docker via docker; podman: unavailable", i18n.t)).toBe("docker：Docker（通过 docker）; podman：不可用");
    expect(formatPreflightDetail("sandbox_vpn_tun", "OrbStack can grant /dev/net/tun and NET_ADMIN at container create", i18n.t)).toBe("OrbStack 可以在容器创建时授予 /dev/net/tun 和 NET_ADMIN");
    await i18n.changeLanguage("en");
  });

  it("passes through unrecognized backend diagnostics", () => {
    expect(formatPreflightDetail("credentials", "credential \"TOKEN\": file unreadable", i18n.t)).toBe("credential \"TOKEN\": file unreadable");
  });
});
