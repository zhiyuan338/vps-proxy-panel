import { ArrowRight, Lock } from "lucide-react";
import { useState } from "react";
import { Logo } from "../App";
import { Button, Input } from "../components/ui";
import { api } from "../lib/api";

export default function Login({ onDone }: { onDone: () => void }) {
  const [pw, setPw] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pw) return;
    setBusy(true);
    setErr("");
    try {
      await api("login", { method: "POST", body: { password: pw } });
      onDone();
    } catch (e: any) {
      setErr(e.message);
      setPw("");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="relative grid min-h-dvh place-items-center overflow-hidden px-5">
      {/* subtle grid + glow */}
      <div
        className="pointer-events-none absolute inset-0 opacity-[.5] dark:opacity-[.35]"
        style={{
          backgroundImage: "linear-gradient(var(--border) 1px, transparent 1px), linear-gradient(90deg, var(--border) 1px, transparent 1px)",
          backgroundSize: "48px 48px",
          maskImage: "radial-gradient(ellipse 60% 50% at 50% 40%, #000 30%, transparent 75%)",
        }}
      />
      <div className="pointer-events-none absolute top-[18%] left-1/2 h-72 w-72 -translate-x-1/2 rounded-full bg-accent opacity-[.12] blur-[90px]" />

      <form onSubmit={submit} className="relative w-full max-w-[360px] animate-fade-in">
        <div className="mb-8 flex flex-col items-center text-center">
          <div className="scale-125">
            <Logo />
          </div>
          <h1 className="mt-5 text-xl font-semibold tracking-tight">登录面板</h1>
          <p className="mt-1.5 text-[13px] text-fg-2">输入安装时设置的管理员密码</p>
        </div>
        <div className="rounded-2xl border border-line bg-surface/80 p-5 shadow-pop backdrop-blur">
          <div className="relative">
            <Lock className="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-fg-3" />
            <Input
              type="password"
              autoFocus
              autoComplete="current-password"
              placeholder="密码"
              value={pw}
              onChange={(e) => setPw(e.target.value)}
              className="h-10 pl-9"
            />
          </div>
          <p className="mt-2 min-h-[18px] text-xs text-bad">{err}</p>
          <Button type="submit" variant="primary" className="mt-1 h-10 w-full" loading={busy} disabled={!pw}>
            登录 {!busy && <ArrowRight className="h-4 w-4" />}
          </Button>
        </div>
        <p className="mt-6 text-center text-xs text-fg-3">
          忘记密码？在服务器上运行 <code className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-fg-2">vpsp passwd</code>
        </p>
      </form>
    </div>
  );
}
