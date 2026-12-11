import { describe, expect, it } from "vitest";
import {
  checksumsUrl,
  detectPlatform,
  downloads,
  hintedArchitecture,
  legacyArchitecture,
  release,
} from "./downloads";

describe("下载中心资产", () => {
  it("当前发布提供一个系统级 Windows MSI 和四个 POSIX 压缩包", () => {
    expect(downloads.windows.map((item) => item.filename)).toEqual([
      "git-next-0.5.1-go-windows-x64.msi",
    ]);
    expect(downloads.macos.map((item) => item.arch)).toEqual(["arm64", "x64"]);
    expect(downloads.linux.map((item) => item.arch)).toEqual(["x64", "arm64"]);
    for (const asset of Object.values(downloads).flat()) {
      expect(asset.href).toBe(
        `https://github.com/neko233-com/git-next/releases/download/${release}/${asset.filename}`,
      );
    }
    expect(checksumsUrl).toContain(`/download/${release}/SHA256SUMS`);
  });
});

describe("推荐平台和架构", () => {
  it("普通 Windows UA 推荐 Windows x64 MSI", () => {
    const browser = { userAgent: "Windows NT 10.0", platform: "Win32", maxTouchPoints: 0 };
    expect(detectPlatform(browser)).toBe("windows");
    expect(legacyArchitecture("windows", browser)).toBe("x64");
  });

  it("识别传统 Linux ARM64，并保留 macOS 与 Linux 的模糊架构", () => {
    const browser = { userAgent: "Linux aarch64", platform: "Linux aarch64", maxTouchPoints: 0 };
    expect(legacyArchitecture("linux", browser)).toBe("arm64");
    expect(
      legacyArchitecture("linux", {
        ...browser,
        userAgent: "Linux x86_64",
        platform: "Linux x86_64",
      }),
    ).toBeUndefined();
    expect(
      legacyArchitecture("macos", {
        ...browser,
        userAgent: "Macintosh; Intel",
        platform: "MacIntel",
      }),
    ).toBeUndefined();
    expect(
      detectPlatform({ userAgent: "Macintosh; Intel", platform: "MacIntel", maxTouchPoints: 5 }),
    ).toBeUndefined();
  });

  it("使用高精度提示识别 Windows ARM64，并忽略拒绝结果", async () => {
    const browser = { userAgent: "Windows NT 10.0", platform: "Win32", maxTouchPoints: 0 };
    expect(
      await hintedArchitecture({
        ...browser,
        userAgentData: {
          getHighEntropyValues: async () => ({ architecture: "arm", bitness: "64" }),
        },
      }),
    ).toBe("arm64");
    expect(
      await hintedArchitecture({
        ...browser,
        userAgentData: {
          getHighEntropyValues: async () => {
            throw new Error("denied");
          },
        },
      }),
    ).toBeUndefined();
  });
});
