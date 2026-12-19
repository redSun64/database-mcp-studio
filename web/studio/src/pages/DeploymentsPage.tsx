import { msg, locale } from "@/lib/i18n";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { downloadWorkspace } from "@/lib/archive";
import { Download, Eye, History, Rocket, RotateCcw } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api } from "@/lib/api";

export function DeploymentsPage({ tenant, onPublish, publishing, changes }: {
  changes: React.ReactNode;
  tenant: string; onPublish: () => void; publishing: boolean;
}) {
  const qc = useQueryClient();
  const deployments = useQuery({ queryKey: ["deployments", tenant], queryFn: () => api.listDeployments(tenant) });
  const live = deployments.data?.find(d => d.status === "published");
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [snapshotModal, setSnapshotModal] = useState<{ version: number; json: string } | null>(null);

  const rollbackMut = useMutation({
    mutationFn: (version: number) => api.rollback(tenant, version),
    onSuccess: (dep) => {
      setErrorMsg(null);
      qc.invalidateQueries({ queryKey: ["deployments", tenant] });
      toast.success(msg("已回滚并生成新版本 v{0}", dep.version));
    },
    onError: (err: Error) => {
      setErrorMsg(err.message);
      toast.error(msg("回滚失败：{0}", err.message));
    },
  });

  return (
    <div className="release-page space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{msg("发布与版本回滚")}</h1>

      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Rocket className="size-4" />
            {msg("待发布变更")} {live && <span className="state ml-2 font-normal">{msg("当前线上 v")}{live.version}</span>}
          </CardTitle>
          <Button onClick={onPublish} disabled={publishing || rollbackMut.isPending}>
            {publishing ? msg("正在构建发布...") : msg("发布上线")}
          </Button>
        </CardHeader>
        <CardContent className="space-y-3">
          {changes}

          {errorMsg && (
            <Alert variant="destructive">
              <AlertTitle>{msg("回滚未完成")}</AlertTitle>
              <AlertDescription className="font-mono text-xs">{errorMsg}</AlertDescription>
            </Alert>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <History className="size-4" />
            {msg("历史发布记录")}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <Table className="versions">
            <TableHeader>
              <TableRow>
                <TableHead>{msg("版本")}</TableHead>
                <TableHead>{msg("状态")}</TableHead>
                <TableHead>{msg("发布说明")}</TableHead>
                <TableHead>{msg("时间")}</TableHead>
                <TableHead className="text-right">{msg("操作")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(deployments.data ?? []).length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="py-8 text-center text-xs text-muted-foreground">
                    {deployments.isPending ? msg("加载中…") : deployments.isError ? msg("版本加载失败，请刷新重试") : msg("暂无发布历史，请先点击上方「发布上线」。")}
                  </TableCell>
                </TableRow>
              ) : (
                (deployments.data ?? []).map((dep) => (
                  <TableRow key={dep.id}>
                    <TableCell className="font-mono font-semibold">v{dep.version}</TableCell>
                    <TableCell>
                      <Badge
                        variant={
                          dep.status === "published"
                            ? "default"
                            : dep.status === "failed"
                            ? "destructive"
                            : "secondary"
                        }
                      >
                        {dep.status === "published"
                          ? dep.id === live?.id ? msg("当前版本") : msg("已发布")
                          : dep.status === "failed"
                          ? msg("失败")
                          : dep.status}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {dep.message || "—"}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {new Date(dep.createdAt).toLocaleString(locale)}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex justify-end gap-1.5">
                        {dep.status === "published" && (
                          <Button size="sm" variant="ghost" onClick={() => void downloadWorkspace(tenant, dep.version).catch(err => toast.error(err.message))}>
                            <Download />{msg("导出 ZIP")}
                          </Button>
                        )}
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() =>
                            setSnapshotModal({ version: dep.version, json: dep.snapshotJson })
                          }
                        >
                          <Eye className="size-3.5" />
                          {msg("查看快照")}
                        </Button>
                        {dep.status === "published" && dep.id !== live?.id && (
                          <AlertDialog>
                            <AlertDialogTrigger asChild>
                              <Button size="sm" variant="outline" disabled={rollbackMut.isPending || publishing}>
                                <RotateCcw className="size-3.5" />
                                {msg("回滚")}
                              </Button>
                            </AlertDialogTrigger>
                            <AlertDialogContent>
                              <AlertDialogHeader>
                                <AlertDialogTitle>{msg("确认回滚至 v{0}？", dep.version)}</AlertDialogTitle>
                                <AlertDialogDescription>
                                  {msg("系统将以 v")}{dep.version} {msg("的配置快照重新构建运行时并立即生效。")}
                                </AlertDialogDescription>
                              </AlertDialogHeader>
                              <AlertDialogFooter>
                                <AlertDialogCancel>{msg("取消")}</AlertDialogCancel>
                                <AlertDialogAction onClick={() => rollbackMut.mutate(dep.version)}>
                                  {msg("确认回滚")}
                                </AlertDialogAction>
                              </AlertDialogFooter>
                            </AlertDialogContent>
                          </AlertDialog>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Dialog open={!!snapshotModal} onOpenChange={(o) => !o && setSnapshotModal(null)}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {msg("发布快照")} <code className="font-mono text-sm">v{snapshotModal?.version}</code>
            </DialogTitle>
          </DialogHeader>
          <pre className="max-h-[60vh] overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
            {snapshotModal
              ? JSON.stringify(JSON.parse(snapshotModal.json || "{}"), null, 2)
              : ""}
          </pre>
        </DialogContent>
      </Dialog>
    </div>
  );
}
