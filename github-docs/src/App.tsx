import { useCallback, useEffect, useState } from "react";
import { findSection, sections } from "./content";
import { Article } from "./components/Article";
import { DownloadPage } from "./components/DownloadPage";
import { Icon } from "./components/Icon";
import { Sidebar } from "./components/Sidebar";
import { Toc } from "./components/Toc";

type Theme = "light" | "dark";
const THEME_KEY = "git-next-docs-theme";

function readTheme(): Theme {
  try {
    const saved = window.localStorage.getItem(THEME_KEY);
    if (saved === "light" || saved === "dark") return saved;
  } catch {
    // The theme can still follow the system when storage is disabled.
  }
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export default function App() {
  const [hash, setHash] = useState(() => window.location.hash);
  const [theme, setTheme] = useState<Theme>(readTheme);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [route, anchor] = hash.replace(/^#\/?/, "").split("/");
  const currentId = sections.some((item) => item.id === route) ? route : "download";
  const section = findSection(currentId);
  const download = currentId === "download";
  const tutorial = currentId === "tutorial";

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  useEffect(() => {
    if (!window.location.hash) window.history.replaceState(null, "", "#/download");
    const update = () => {
      setHash(window.location.hash);
      setMobileOpen(false);
    };
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);

  useEffect(() => {
    const target = anchor && document.getElementById(`${currentId}-${anchor}`);
    if (target) {
      target.scrollIntoView();
      target.focus({ preventScroll: true });
    } else {
      window.scrollTo(0, 0);
    }
  }, [currentId, anchor]);

  const navigate = useCallback((id: string) => {
    window.location.hash = `#/${id}`;
    setMobileOpen(false);
  }, []);

  function toggleTheme() {
    const next = theme === "dark" ? "light" : "dark";
    setTheme(next);
    try {
      window.localStorage.setItem(THEME_KEY, next);
    } catch {
      // The selected theme remains available in this session.
    }
  }

  return (
    <div className="app-shell">
      <a
        className="skip-link"
        href="#main"
        onClick={(event) => {
          event.preventDefault();
          document.getElementById("main")?.focus();
        }}
      >
        跳到正文
      </a>

      <header className="product-header">
        <div className="landing-width product-header-inner">
          <a className="product-brand" href="#/download">
            <span aria-hidden="true">›_</span> git-next
          </a>
          <nav aria-label="git-next">
            <a href="#/download" aria-current={download ? "page" : undefined}>
              下载
            </a>
            <a href="#/tutorial" aria-current={tutorial ? "page" : undefined}>
              Git 教学
            </a>
            <a href="#/home" aria-current={!download && !tutorial ? "true" : undefined}>
              文档
            </a>
          </nav>
          <div className="product-header-actions">
            <a className="product-source" href="https://github.com/neko233-com/git-next">
              GitHub <span aria-hidden="true">↗</span>
            </a>
            <button
              type="button"
              className="product-theme"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "切换到浅色" : "切换到深色"}
              aria-pressed={theme === "dark"}
            >
              <Icon name={theme === "dark" ? "sun" : "moon"} size={17} />
            </button>
            {!download ? (
              <button
                type="button"
                className="product-menu"
                aria-label="打开文档导航"
                aria-expanded={mobileOpen}
                onClick={() => setMobileOpen(true)}
              >
                <Icon name="menu" size={19} />
              </button>
            ) : null}
          </div>
        </div>
      </header>

      {!download ? (
        <Sidebar
          currentId={currentId}
          onNavigate={navigate}
          theme={theme}
          onToggleTheme={toggleTheme}
          mobileOpen={mobileOpen}
          onCloseMobile={() => setMobileOpen(false)}
        />
      ) : null}
      {!download && mobileOpen ? (
        <button
          type="button"
          className="sidebar-backdrop"
          aria-label="关闭导航菜单"
          onClick={() => setMobileOpen(false)}
        />
      ) : null}

      {download ? (
        <main id="main" tabIndex={-1}>
          <DownloadPage section={section} />
        </main>
      ) : (
        <div className="page">
          <div className="content-layout">
            <main id="main" className="main" tabIndex={-1}>
              <Article key={section.id} section={section} onNavigate={navigate} />
            </main>
            <Toc section={section} />
          </div>
        </div>
      )}
      <footer className={download ? "page-footer landing-width" : "page-footer docs-footer"}>
        <span>git-next</span>
        <nav aria-label="相关文档">
          <a href="#/tutorial">Git 教学</a>
          <a href="#/limits">兼容性</a>
          <a href="https://github.com/neko233-com/git-next/releases">历史版本</a>
        </nav>
      </footer>
    </div>
  );
}
