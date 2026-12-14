import { KeyRound, LayoutDashboard, LogOut, Monitor, Moon, Server, Settings as SettingsIcon, Sun } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Toaster } from "sonner";
import { TipProvider, Tip } from "./components/ui";
import { api, setUnauthorizedHandler, type UpdateStatus } from "./lib/api";
import { useApi, useRoute, useTheme, type ThemePref } from "./lib/hooks";
import { cn } from "./lib/utils";
import Keys from "./pages/Keys";
import Login from "./pages/Login";
import Nodes from "./pages/Nodes";
import Overview from "./pages/Overview";
import Settings from "./pages/Settings";

const nav = [
  { id: "overview", label: "概览", icon: LayoutDashboard },
  { id: "keys", label: "订阅 Key", short: "Key", icon: KeyRound },
  { id: "nodes", label: "节点", icon: Server },
  { id: "settings", label: "设置", icon: SettingsIcon },
];

export default function App() {
  const [authed, setAuthed] = useState<boolean | null>(null);
  const [version, setVersion] = useState("");
  const [theme, setTheme] = useTheme();

  useEffect(() => {
    setUnauthorizedHandler(() => setAuthed(false));
    api<{ version: string }>("me")
      .then((r) => {
        setVersion(r.version);
        setAuthed(true);
      })
      .catch(() => setAuthed(false));
  }, []);

  return (
    <TipProvider>
      <Toaster
        position="top-center"
        toastOptions={{
          className: "!bg-elevated !text-fg !border-line !shadow-pop !rounded-xl !text-[13px]",
        }}
      />
      {authed === null ? null : authed ? (
        <Shell version={version} theme={theme} setTheme={setTheme} onLogout={() => setAuthed(false)} />
      ) : (
        <Login onDone={() => setAuthed(true)} />
      )}
    </TipProvider>
  );
}

function Shell({ version, theme, setTheme, onLogout }: { version: string; theme: ThemePref; setTheme: (t: ThemePref) => void; onLogout: () => void }) {
  const [route, go] = useRoute();
  const page = nav.find((n) => n.id === route) ? route : "overview";
  const { data: upd } = useApi<UpdateStatus>("update", 30 * 60_000);

  useEffect(() => {
    window.scrollTo(0, 0);
  }, [page]);

  const logout = async () => {
    await api("logout", { method: "POST" }).catch(() => {});
    onLogout();
  };

  const nextTheme: Record<ThemePref, ThemePref> = { system: "light", light: "dark", dark: "system" };
  const ThemeIcon = theme === "light" ? Sun : theme === "dark" ? Moon : Monitor;
  const themeLabel = { system: "跟随系统", light: "浅色", dark: "深色" }[theme];

  let content: ReactNode;
  switch (page) {
    case "keys":
      content = <Keys />;
      break;
    case "nodes":
      content = <Nodes />;
      break;
    case "settings":
      content = <Settings version={version} />;
      break;
    default:
      content = <Overview go={go} />;
  }

  return (
    <div className="min-h-dvh md:pl-[232px]">
      {/* Desktop sidebar */}
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-[232px] flex-col border-r border-line bg-bg md:flex">
        <div className="flex h-14 items-center gap-2.5 px-5">
          <Logo />
          <span className="text-[15px] font-semibold tracking-tight">VPS Panel</span>
        </div>
        <nav className="flex-1 space-y-0.5 px-3 py-2">
          {nav.map((n) => (
            <button
              key={n.id}
              onClick={() => go(n.id)}
              className={cn(
                "flex w-full items-center gap-3 rounded-lg px-3 py-2 text-[13px] font-medium transition-colors",
                page === n.id ? "bg-surface-2 text-fg" : "text-fg-2 hover:bg-surface-2/60 hover:text-fg",
              )}
            >
              <n.icon className={cn("h-4 w-4", page === n.id ? "text-accent" : "text-fg-3")} />
              {n.label}
            </button>
          ))}
        </nav>
        <div className="flex items-center justify-between border-t border-line px-3 py-3">
          <span className="flex items-center gap-2 px-2">
            <span className="font-mono text-[11px] text-fg-3">{version}</span>
            {upd?.available && (
              <button onClick={() => go("settings")} className="inline-flex items-center gap-1 text-[11px] font-medium text-accent hover:underline">
                <span className="h-1.5 w-1.5 rounded-full bg-accent" />
                有新版本
              </button>
            )}
          </span>
          <div className="flex items-center gap-0.5">
            <Tip content={`主题：${themeLabel}`}>
              <button onClick={() => setTheme(nextTheme[theme])} className="rounded-md p-2 text-fg-2 hover:bg-surface-2 hover:text-fg" aria-label="切换主题">
                <ThemeIcon className="h-4 w-4" />
              </button>
            </Tip>
            <Tip content="退出登录">
              <button onClick={logout} className="rounded-md p-2 text-fg-2 hover:bg-surface-2 hover:text-fg" aria-label="退出登录">
                <LogOut className="h-4 w-4" />
              </button>
            </Tip>
          </div>
        </div>
      </aside>

      {/* Mobile top bar */}
      <header className="sticky top-0 z-30 flex h-12 items-center justify-between border-b border-line bg-bg/80 px-4 backdrop-blur-xl md:hidden">
        <div className="flex items-center gap-2">
          <Logo small />
          <span className="text-[15px] font-semibold">{nav.find((n) => n.id === page)?.label}</span>
        </div>
        <div className="flex items-center">
          <button onClick={() => setTheme(nextTheme[theme])} className="rounded-md p-2 text-fg-2" aria-label="切换主题">
            <ThemeIcon className="h-[18px] w-[18px]" />
          </button>
          <button onClick={logout} className="rounded-md p-2 text-fg-2" aria-label="退出登录">
            <LogOut className="h-[18px] w-[18px]" />
          </button>
        </div>
      </header>

      <main key={page} className="mx-auto max-w-[1180px] animate-fade-in px-4 pt-5 pb-28 md:px-8 md:pt-8 md:pb-12">
        {content}
      </main>

      {/* Mobile tab bar */}
      <nav className="pb-safe fixed inset-x-0 bottom-0 z-30 border-t border-line bg-bg/85 backdrop-blur-xl md:hidden">
        <div className="grid grid-cols-4">
          {nav.map((n) => (
            <button
              key={n.id}
              onClick={() => go(n.id)}
              className={cn("flex flex-col items-center gap-1 pt-2 pb-1.5 text-[11px] font-medium", page === n.id ? "text-accent" : "text-fg-3")}
            >
              <n.icon className="h-[22px] w-[22px]" strokeWidth={page === n.id ? 2.2 : 1.8} />
              {n.short ?? n.label}
            </button>
          ))}
        </div>
      </nav>
    </div>
  );
}

export function Logo({ small }: { small?: boolean }) {
  return (
    <div className={cn("grid place-items-center rounded-lg bg-accent text-white shadow-[inset_0_1px_0_rgba(255,255,255,.2)]", small ? "h-6 w-6" : "h-7 w-7")}>
      <svg viewBox="0 0 32 32" className={small ? "h-4 w-4" : "h-[18px] w-[18px]"}>
        <path d="M9 11.5 16 8l7 3.5v9L16 24l-7-3.5z" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinejoin="round" />
        <path d="M9 11.5 16 15l7-3.5M16 15v9" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinejoin="round" opacity=".65" />
      </svg>
    </div>
  );
}
