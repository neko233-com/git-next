import { type KeyboardEvent, useEffect, useState } from "react";
import { type Section } from "../content";
import {
  checksumsUrl,
  detectPlatform,
  downloads,
  hintedArchitecture,
  legacyArchitecture,
  type Platform,
  platformLabels,
  platforms,
  release,
  releasesUrl,
  releaseUrl,
} from "../downloads";

const platformNotes: Record<Platform, string> = {
  windows: "系统级安装 · 需要管理员权限 · 未签名",
  macos: "两个版本均为 .tar.gz，可在「关于本机」查看芯片。",
  linux: "两个版本均为 .tar.gz，运行 uname -m 查看架构。",
};

const learningLinks = [
  {
    route: "tutorial/first-commit",
    command: "git add",
    name: "暂存与提交",
    text: "把选定的改动保存到历史。",
  },
  {
    route: "tutorial/branches",
    command: "git switch",
    name: "分支与合并",
    text: "在分支上修改，再把成果合回主线。",
  },
  {
    route: "tutorial/remote",
    command: "git pull",
    name: "远端协作",
    text: "克隆仓库、同步改动和推送分支。",
  },
];

function TerminalPreview() {
  return (
    <figure className="landing-terminal">
      <figcaption>
        <span aria-hidden="true">● ● ●</span>终端 / 查看改动
      </figcaption>
      <div className="terminal-panes">
        <div>
          <p>工作区</p>
          <pre>
            <code>
              <b>$</b>
              {" git status --short\n M README.md\n\n"}
              <b>$</b>
              {" git diff --stat\n README.md | 1 +\n 1 file changed, 1 insertion(+)"}
            </code>
          </pre>
        </div>
        <div>
          <p>差异预览</p>
          <pre>
            <code>
              <b>$</b>
              {" git diff -- README.md\n"}
              <em>{"@@ -1 +1,2 @@\n"}</em>
              {" # Git 练习\n"}
              <strong>+我的第一次 Git 修改。</strong>
            </code>
          </pre>
        </div>
      </div>
    </figure>
  );
}

export function DownloadPage({ section }: { section: Section }) {
  const [device] = useState(() => detectPlatform(navigator));
  const [selected, setSelected] = useState<Platform>(device ?? "windows");
  const [architecture, setArchitecture] = useState(() => legacyArchitecture(device, navigator));

  useEffect(() => {
    if (!device) return;
    let active = true;
    void hintedArchitecture(navigator).then((hint) => {
      if (active && hint) setArchitecture(hint);
    });
    return () => {
      active = false;
    };
  }, [device]);

  function handleTabKey(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    let nextIndex: number;
    switch (event.key) {
      case "ArrowLeft":
        nextIndex = (index + platforms.length - 1) % platforms.length;
        break;
      case "ArrowRight":
        nextIndex = (index + 1) % platforms.length;
        break;
      case "Home":
        nextIndex = 0;
        break;
      case "End":
        nextIndex = platforms.length - 1;
        break;
      default:
        return;
    }
    event.preventDefault();
    const next = platforms[nextIndex];
    if (!next) return;
    setSelected(next);
    document.getElementById(`tab-${next}`)?.focus();
  }

  return (
    <div className="landing-width">
      <section className="landing-hero" aria-labelledby="landing-title">
        <a className="landing-release" href={releaseUrl}>
          git-next {release} <span aria-hidden="true">↗</span>
        </a>
        <h1 id="landing-title">
          熟悉的 Git<span>，</span>
          <br className="landing-break" />
          新的客户端<span>。</span>
        </h1>
        <p className="landing-intro">{section.summary}</p>
        <div className="landing-downloads" id="download-platforms">
          <div className="landing-tabs" role="tablist" aria-label="选择下载平台">
            {platforms.map((platform, index) => (
              <button
                key={platform}
                id={`tab-${platform}`}
                type="button"
                role="tab"
                tabIndex={selected === platform ? 0 : -1}
                aria-controls={`panel-${platform}`}
                aria-selected={selected === platform}
                onClick={() => setSelected(platform)}
                onKeyDown={(event) => handleTabKey(event, index)}
              >
                {platformLabels[platform]}
              </button>
            ))}
          </div>
          {platforms.map((platform) => {
            const recommended =
              device === platform ? architecture : platform === "windows" ? "x64" : undefined;
            const unsupportedWindows = platform === "windows" && recommended !== "x64";
            return (
              <div
                className="landing-panel"
                key={platform}
                id={`panel-${platform}`}
                role="tabpanel"
                aria-labelledby={`tab-${platform}`}
                hidden={platform !== selected}
              >
                <div className="landing-actions">
                  {downloads[platform].map((asset) => (
                    <a
                      key={asset.arch}
                      className={
                        asset.arch === recommended
                          ? "landing-button landing-primary"
                          : "landing-button"
                      }
                      href={asset.href}
                      title={asset.filename}
                    >
                      <span aria-hidden="true">↓</span> {asset.label}
                    </a>
                  ))}
                </div>
                <p className="landing-note">
                  {unsupportedWindows
                    ? "此版本只有 x64 系统级 MSI，你的设备架构没有对应的原生安装包。"
                    : platformNotes[platform]}
                </p>
                <p className="landing-note">
                  {platform === "windows"
                    ? "校验 MSI 后双击安装，再打开新的终端运行 git --version。"
                    : "校验并解压后，将 bin/git 放入 PATH 上的目录。"}
                </p>
              </div>
            );
          })}
          <div className="landing-links">
            <a href={checksumsUrl}>SHA-256 校验</a>
            <a
              href={`https://github.com/neko233-com/git-next/blob/${release}/docs/INSTALLATION.md`}
            >
              安装与卸载
            </a>
            <a href={releasesUrl}>
              所有版本 <span aria-hidden="true">↗</span>
            </a>
          </div>
        </div>
      </section>

      <TerminalPreview />

      <section className="landing-learn" aria-labelledby="landing-learn-title">
        <div className="landing-section-head">
          <div>
            <h2 id="landing-learn-title">从第一次提交开始</h2>
            <p>跟着命令练习，了解 Git 怎样记录和分享改动。</p>
          </div>
          <a className="landing-button landing-primary" href="#/tutorial">
            打开 Git 教学 <span aria-hidden="true">→</span>
          </a>
        </div>
        <div className="landing-learn-grid">
          {learningLinks.map((item) => (
            <a key={item.route} href={`#/${item.route}`}>
              <code>{item.command}</code>
              <strong>{item.name}</strong>
              <span>{item.text}</span>
            </a>
          ))}
        </div>
      </section>
    </div>
  );
}
