import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Key } from "lucide-react";
import { toast } from "sonner";
import { msg } from "@/lib/i18n";
import { getAdminToken, setAdminToken } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export function SettingsPage() {
  const qc = useQueryClient();
  const [adminToken, setTok] = useState(getAdminToken());
  const handleSaveToken = () => {
    setAdminToken(adminToken.trim());
    qc.removeQueries({ type: "inactive" });
    qc.invalidateQueries();
    toast.success(msg("已保存控制台管理员凭据"));
  };

  return (
    <div className="space-y-6">
      <h1>{msg("设置")}</h1>
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Key className="size-4" />
            {msg("控制台管理员 Token")}
          </CardTitle>
          <CardDescription>
            {msg("仅当服务端配置了")} <code className="font-mono">TOOLBOX_STUDIO_ADMIN_TOKEN</code>{" "}
            {msg("时需要填写。")}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-wrap items-end gap-3">
          <div className="w-full max-w-sm space-y-1.5">
            <Label htmlFor="admin-tok">Bearer Token</Label>
            <Input
              id="admin-tok"
              type="password"
              value={adminToken}
              onChange={(e) => setTok(e.target.value)}
              placeholder={msg("输入管理员令牌...")}
              className="font-mono text-xs"
            />
          </div>
          <Button onClick={handleSaveToken}>{msg("保存凭据")}</Button>
        </CardContent>
      </Card>
    </div>
  );
}
