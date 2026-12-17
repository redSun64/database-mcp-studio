import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import {
  ChevronDown,
  KeyRound,
  LogOut,
  MonitorSmartphone,
  ShieldCheck,
  Trash2,
  UserRound,
} from "lucide-react";
import { toast } from "sonner";
import { api, type AdminUser, type AuthSessionItem } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export function AccountMenu({
  user,
  onLoggedOut,
  onManageWorkspaces,
}: {
  user: AdminUser;
  onLoggedOut: () => void;
  onManageWorkspaces?: () => void;
}) {
  const qc = useQueryClient();
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [sessionsOpen, setSessionsOpen] = useState(false);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [sessions, setSessions] = useState<AuthSessionItem[]>([]);
  const [sessionsLoading, setSessionsLoading] = useState(false);

  const logout = async () => {
    try {
      await api.logout();
    } catch {
      // Cookiewill be cleared by the server when session is already invalid.
    }
    qc.clear();
    onLoggedOut();
  };

  const changePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    if (newPassword.length < 12) {
      setError(msg("新密码至少需要 12 位"));
      return;
    }
    if (newPassword !== confirmPassword) {
      setError(msg("两次输入的新密码不一致"));
      return;
    }
    setPending(true);
    try {
      await api.changePassword(currentPassword, newPassword);
      setPasswordOpen(false);
      toast.success(msg("密码已修改，请重新登录"));
      qc.clear();
      onLoggedOut();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setPending(false);
    }
  };

  const openSessions = async () => {
    setSessionsOpen(true);
    setSessionsLoading(true);
    try {
      setSessions(await api.sessions());
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSessionsLoading(false);
    }
  };

  const revokeSession = async (session: AuthSessionItem) => {
    try {
      await api.revokeSession(session.id);
      if (session.current) {
        qc.clear();
        onLoggedOut();
        return;
      }
      setSessions((items) => items.filter((item) => item.id !== session.id));
      toast.success(msg("已撤销该会话"));
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className="gap-2 px-2" aria-label={msg("管理员菜单")}>
            <span className="flex size-6 items-center justify-center rounded-full bg-muted text-2xs font-semibold">
              {user.username.slice(0, 1).toUpperCase()}
            </span>
            <span className="hidden max-w-28 truncate text-xs font-medium sm:inline">{user.username}</span>
            <ChevronDown className="size-3 opacity-60" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-56">
          <DropdownMenuLabel className="space-y-0.5">
            <div className="flex items-center gap-1.5 text-xs font-medium">
              <ShieldCheck className="size-3.5 text-primary" />
              {user.username}
            </div>
            <div className="text-2xs font-normal text-muted-foreground">
              {user.role === "super_admin" ? msg("超级管理员") : user.role}
            </div>
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          {onManageWorkspaces && (
            <DropdownMenuItem onClick={onManageWorkspaces}>
              <UserRound className="size-4" />
              {msg("工作空间管理")}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onClick={() => setPasswordOpen(true)}>
            <KeyRound className="size-4" />
            {msg("修改密码")}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={openSessions}>
            <MonitorSmartphone className="size-4" />
            {msg("Session 管理")}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={logout} className="text-destructive focus:text-destructive">
            <LogOut className="size-4" />
            {msg("退出登录")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Dialog open={passwordOpen} onOpenChange={setPasswordOpen}>
        <DialogContent>
          <form onSubmit={changePassword}>
            <DialogHeader>
              <DialogTitle>{msg("修改密码")}</DialogTitle>
              <DialogDescription>{msg("修改成功后所有现有 Session 将立即失效，需要重新登录。")}</DialogDescription>
            </DialogHeader>
            <div className="space-y-3 py-4">
              <div className="space-y-1.5">
                <Label htmlFor="current-password">{msg("当前密码")}</Label>
                <Input
                  id="current-password"
                  type="password"
                  autoComplete="current-password"
                  value={currentPassword}
                  onChange={(e) => setCurrentPassword(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="new-password">{msg("新密码")}</Label>
                <Input
                  id="new-password"
                  type="password"
                  autoComplete="new-password"
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="confirm-password">{msg("确认新密码")}</Label>
                <Input
                  id="confirm-password"
                  type="password"
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                />
              </div>
              {error && <p className="text-xs text-destructive" role="alert">{error}</p>}
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setPasswordOpen(false)}>
                {msg("取消")}
              </Button>
              <Button type="submit" disabled={pending || !currentPassword || !newPassword}>
                {pending ? msg("正在保存…") : msg("修改密码")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={sessionsOpen} onOpenChange={setSessionsOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{msg("Session 管理")}</DialogTitle>
            <DialogDescription>{msg("查看并撤销当前管理员的有效登录会话。")}</DialogDescription>
          </DialogHeader>
          <div className="max-h-80 space-y-2 overflow-auto py-2">
            {sessionsLoading ? (
              <p className="text-xs text-muted-foreground">{msg("正在加载 Session…")}</p>
            ) : sessions.length === 0 ? (
              <p className="text-xs text-muted-foreground">{msg("没有有效 Session")}</p>
            ) : (
              sessions.map((session) => (
                <div key={session.id} className="flex items-center justify-between gap-3 rounded-md border px-3 py-2 text-xs">
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex items-center gap-2 font-medium">
                      {session.current ? msg("当前会话") : msg("其他会话")}
                      {session.current && <span className="size-1.5 rounded-full bg-primary" />}
                    </div>
                    <div className="text-2xs text-muted-foreground">
                      {msg("最近活动：{0}", new Date(session.lastSeenAt).toLocaleString())}
                    </div>
                    <div className="text-2xs text-muted-foreground">
                      {msg("过期时间：{0}", new Date(session.expiresAt).toLocaleString())}
                    </div>
                  </div>
                  <Button size="icon-xs" variant="ghost" title={msg("撤销会话")} onClick={() => revokeSession(session)}>
                    <Trash2 className="size-3.5 text-destructive" />
                  </Button>
                </div>
              ))
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setSessionsOpen(false)}>
              {msg("关闭")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
