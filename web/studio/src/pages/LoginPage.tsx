import { useState } from "react";
import { Database, LockKeyhole, LogIn } from "lucide-react";
import { api } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export function LoginPage({ onSuccess }: { onSuccess: () => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim() || !password) return;
    setPending(true);
    setError("");
    try {
      await api.login(username.trim(), password);
      onSuccess();
    } catch (err) {
      setError((err as Error).message || msg("登录失败"));
    } finally {
      setPending(false);
    }
  };

  return (
    <main className="flex min-h-screen items-center justify-center bg-muted/30 px-4 py-10">
      <div className="w-full max-w-sm space-y-6">
        <div className="flex flex-col items-center gap-3 text-center">
          <div className="flex size-11 items-center justify-center rounded-xl bg-primary text-primary-foreground shadow-sm">
            <Database className="size-5" />
          </div>
          <div>
            <h1 className="text-xl font-semibold tracking-tight">{msg("Database MCP Studio")}</h1>
            <p className="mt-1 text-xs text-muted-foreground">{msg("超级管理员登录")}</p>
          </div>
        </div>

        <Card>
          <CardHeader className="space-y-1.5">
            <CardTitle className="flex items-center gap-2 text-base">
              <LockKeyhole className="size-4" />
              {msg("登录管理控制台")}
            </CardTitle>
            <CardDescription>{msg("登录后可管理多个隔离工作空间、数据源、工具与 MCP 端点。")}</CardDescription>
          </CardHeader>
          <CardContent>
            <form className="space-y-4" onSubmit={submit}>
              <div className="space-y-1.5">
                <Label htmlFor="login-username">{msg("用户名")}</Label>
                <Input
                  id="login-username"
                  name="username"
                  autoComplete="username"
                  autoFocus
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  placeholder="admin"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="login-password">{msg("密码")}</Label>
                <Input
                  id="login-password"
                  name="password"
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </div>
              {error && (
                <p className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive" role="alert">
                  {error}
                </p>
              )}
              <Button type="submit" className="w-full" disabled={pending || !username.trim() || !password}>
                <LogIn className="size-4" />
                {pending ? msg("正在登录…") : msg("登录")}
              </Button>
            </form>
          </CardContent>
        </Card>

        <p className="text-center text-2xs text-muted-foreground">
          {msg("未开放注册或找回密码，请联系管理员通过 CLI 初始化或重置账号。")}
        </p>
      </div>
    </main>
  );
}
