import { msg } from "@/lib/i18n";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Download, Key, Upload } from "lucide-react";
import { toast } from "sonner";
import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useDraft } from "@/hooks/use-draft";
import { Textarea } from "@/components/ui/textarea";
import { api, getAdminToken, setAdminToken } from "@/lib/api";

export function SettingsPage({ tenant }: { tenant: string }) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const [adminToken, setTok] = useState(getAdminToken());
  const [yamlText, setYamlText] = useState("");
  const draft = useDraft(yamlText);

  const yamlQuery = useQuery({
    queryKey: ["export-yaml", tenant],
    queryFn: () => api.exportYAML(tenant),
  });

  const importMut = useMutation({
    mutationFn: () => api.importYAML(tenant, yamlText),
    onSuccess: (sum) => {
      draft.saved(yamlText);
      toast.success(
        msg("导入成功：{0} 个数据源、{1} 个工具、{2} 个 App、{3} 个端点", sum.sources, sum.tools, sum.apps, sum.endpoints)
      );
      qc.invalidateQueries({ queryKey: ["sources", tenant] });
      qc.invalidateQueries({ queryKey: ["tools", tenant] });
      qc.invalidateQueries({ queryKey: ["apps", tenant] });
      qc.invalidateQueries({ queryKey: ["endpoints", tenant] });
      qc.invalidateQueries({ queryKey: ["export-yaml", tenant] });
    },
    onError: (err: Error) => toast.error(msg("导入失败：{0}", err.message)),
  });

  const handleSaveToken = () => {
    setAdminToken(adminToken.trim());
    qc.removeQueries({ type: "inactive" });
    qc.invalidateQueries();
    toast.success(msg("已保存控制台管理员凭据"));
  };

  const handleDownloadYAML = () => {
    if (!yamlQuery.data) return;
    const blob = new Blob([yamlQuery.data], { type: "application/yaml" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${tenant}-tools.yaml`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="settings-page space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{msg("配置与 YAML 导入导出")}</h1>
        <p className="text-sm text-muted-foreground">
          {msg("管理后台鉴权凭据，并与标准 MCP Toolbox")} <code className="font-mono">tools.yaml</code> {msg("双向迁移。")}
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Key className="size-4" />
            {msg("控制台管理员 Token")}
          </CardTitle>
          <CardDescription>
            {msg("仅当服务端配置了")} <code className="font-mono">TOOLBOX_STUDIO_ADMIN_TOKEN</code> {msg("时需要填写。")}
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

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Upload className="size-4" />
              {msg("导入 Toolbox YAML")}
            </CardTitle>
            <CardDescription>
              {msg("粘贴标准扁平或嵌套格式的 tools.yaml，自动解析并写入当前租户草稿。")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <Textarea
              rows={10} aria-label={msg("待导入的 YAML")} disabled={importMut.isPending}
              className="yaml-input font-mono text-xs"
              placeholder={"sources:\n  main_db:\n    type: sqlite\n    database: ./demo.db"}
              value={yamlText}
              onChange={(e) => setYamlText(e.target.value)}
            />
            <Button
              onClick={async () => {
                if (await ask({ title: msg("合并到 {0} 的草稿？", tenant), description: msg("同名配置可能被覆盖，建议先下载备份。"), action: msg("合并配置") })) importMut.mutate();
              }}
              disabled={!yamlText.trim() || importMut.isPending}
            >
              {importMut.isPending ? msg("导入中...") : msg("导入并合并到草稿")}
            </Button>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between">
            <div>
              <CardTitle className="text-base">{msg("导出 Toolbox YAML")}</CardTitle>
              <CardDescription>{msg("敏感字段已自动脱敏处理。")}</CardDescription>
            </div>
            <Button
              variant="outline"
              size="sm"
              onClick={handleDownloadYAML}
              disabled={!yamlQuery.data}
            >
              <Download className="size-4" />
              {msg("下载 YAML")}
            </Button>
          </CardHeader>
          <CardContent>
            <pre className="yaml-export overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
              {yamlQuery.isPending ? msg("正在导出…") : yamlQuery.isError ? yamlQuery.error.message : yamlQuery.data || msg("# 当前租户暂无已启用配置")}
            </pre>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
