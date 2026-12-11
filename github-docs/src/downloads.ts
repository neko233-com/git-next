export const release = "v0.5.1";
export const releasesUrl = "https://github.com/neko233-com/git-next/releases";
export const releaseUrl = `${releasesUrl}/tag/${release}`;
const assetBase = `${releasesUrl}/download/${release}`;
export const checksumsUrl = `${assetBase}/SHA256SUMS`;

export const platforms = ["windows", "macos", "linux"] as const;
export type Platform = (typeof platforms)[number];
type Architecture = "x64" | "arm64" | "unsupported";

export const platformLabels: Record<Platform, string> = {
  windows: "Windows",
  macos: "macOS",
  linux: "Linux",
};

type DownloadAsset = {
  arch: Exclude<Architecture, "unsupported">;
  label: string;
  filename: string;
  href: string;
};

function asset(platform: Platform, arch: DownloadAsset["arch"], label: string): DownloadAsset {
  const extension = platform === "windows" ? "msi" : "tar.gz";
  const filename = `git-next-${release.slice(1)}-go-${platform}-${arch}.${extension}`;
  return { arch, label, filename, href: `${assetBase}/${filename}` };
}

export const downloads: Record<Platform, DownloadAsset[]> = {
  windows: [asset("windows", "x64", "下载 x64 MSI")],
  macos: [asset("macos", "arm64", "Apple 芯片 · ARM64"), asset("macos", "x64", "Intel 芯片 · x64")],
  linux: [asset("linux", "x64", "下载 x64"), asset("linux", "arm64", "下载 ARM64")],
};

type Hints = { architecture?: string; bitness?: string };
type Browser = Pick<Navigator, "userAgent" | "platform" | "maxTouchPoints"> & {
  userAgentData?: {
    platform?: string;
    getHighEntropyValues(keys: string[]): Promise<Hints>;
  };
};

export function detectPlatform(browser: Browser): Platform | undefined {
  const { userAgent, userAgentData, platform, maxTouchPoints } = browser;
  const reported = userAgentData?.platform || platform;
  if (
    /Android|CrOS|iPhone|iPad|iPod|Mobile/i.test(userAgent) ||
    /^(?:Android|Chrome OS|iOS)$/i.test(reported) ||
    (platform === "MacIntel" && maxTouchPoints > 1)
  )
    return;

  if (/^win/i.test(reported) || /Windows NT/i.test(userAgent)) return "windows";
  if (/^mac/i.test(reported) || /Macintosh/i.test(userAgent)) return "macos";
  if (/^linux/i.test(reported) || /Linux/i.test(userAgent)) return "linux";
}

export function legacyArchitecture(
  platform: Platform | undefined,
  browser: Browser,
): Architecture | undefined {
  if (!platform) return;
  const signals = `${browser.userAgent} ${browser.platform}`;
  if (/\b(?:ARM64|aarch64)\b/i.test(signals)) return "arm64";
  if (/\b(?:ARM|armv[5-8]\w*|i[3-6]86)\b/i.test(signals)) return "unsupported";
  // Browsers can report MacIntel or Linux x86_64 on ARM64.
  if (platform === "windows") return "x64";
}

export async function hintedArchitecture(browser: Browser): Promise<Architecture | undefined> {
  try {
    const hints = await browser.userAgentData?.getHighEntropyValues(["architecture", "bitness"]);
    if (!hints?.architecture || !hints.bitness) return;
    if (hints.bitness !== "64") return "unsupported";
    if (hints.architecture === "arm") return "arm64";
    if (hints.architecture === "x86") return "x64";
    return "unsupported";
  } catch {
    // Legacy signals remain available when client hints are denied.
  }
}
