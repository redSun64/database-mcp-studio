import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { downloadWorkspace } from "@/lib/archive";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Download, RefreshCw, Upload } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { EDITOR_THEME, Editor } from "@/components/Workbench";
import { useConfirm } from "@/components/ConfirmProvider";
import { useDraft } from "@/hooks/use-draft";
import { api } from "@/lib/api";
import { msg } from "@/lib/i18n";
import { copyText } from "@/lib/workspace";

type Props = { tenant: string; dark: boolean };

export default function YamlPage({ tenant, dark }: Props) {
  const { data, error, refetch } = useQuery({
    queryKey: ["draft", tenant],
    queryFn: () => api.draft(tenant),
    gcTime: 0,
    staleTime: 0,
    refetchOnWindowFocus: false,
  });
  if (!data) return <p role="status">{error?.message ?? msg("加载中")}</p>;
  return (
    <DraftEditor
      key={tenant}
      tenant={tenant}
      dark={dark}
      initial={data}
      reload={async () => (await refetch({ throwOnError: true })).data!}
    />
  );
}

type Source = { yaml: string; revision: string };

function DraftEditor({
  tenant,
  dark,
  initial,
  reload,
}: Props & { initial: Source; reload: () => Promise<Source> }) {
  const [base, setBase] = useState(initial);
  const [text, setText] = useState(initial.yaml ?? "");
  const [files, setFiles] = useState<File[]>([]);
  const qc = useQueryClient();
  const ask = useConfirm();
  const draft = useDraft(JSON.stringify([text, files.map((f) => f.name)]));
  const [reading, setReading] = useState(false);
  const [mode, setMode] = useState("replace");
  const releases = useQuery({ queryKey: ["deployments", tenant], queryFn: () => api.listDeployments(tenant) });
  const live = releases.data?.find(d => d.status === "published");
  const archive = files.some((f) => f.name.toLowerCase().endsWith(".zip"));

  async function refresh() {
    const latest = await reload();
    setMode("replace");
    setBase(latest);
    setText(latest.yaml ?? "");
    setFiles([]);
    draft.saved(JSON.stringify([latest.yaml ?? "", []]));
  }
  const review = useMutation({
    mutationFn: async (save: boolean) => {
      const form = new FormData();
      form.set(archive ? "editedYaml" : "yaml", text);
      form.set("mode", mode);
      form.set("baseRevision", base.revision);
      files.forEach((file) => form.append("files", file));
      const result = await api.editDraft(tenant, form, true);
      if (save && result.changes.length) {
        const removed = result.changes.filter((c) => c.action === "delete");
        const summary = result.changes.map((c) => c.action + " " + c.kind + " " + c.name).join(" · ");
        if (
          await ask({
            title: removed.length ? msg("确认删除并保存草稿？") : msg("保存这些变更？"),
            description: tenant + " · " + summary,
            action: msg("保存草稿"),
          })
        ) {
          form.set("confirmDelete", String(removed.length > 0));
          await api.editDraft(tenant, form, false);
          await qc.invalidateQueries({ predicate: (q) => q.queryKey[1] === tenant && q.queryKey[0] !== "draft" });
          await refresh();
          toast.success(msg("草稿已保存，尚未发布"));
          return;
        }
      }
      return result;
    },
    onError: (err: Error) => toast.error(msg("操作失败：{0}", err.message)),
  });
  const busy = reading || review.isPending;
  const attach = async (items: File[]) => {
    if (!items.length) return;
    const yaml = items.filter((f) => /\.ya?ml$/i.test(f.name));
    if (yaml.length > 1 || (items.some((f) => f.name.toLowerCase().endsWith(".zip")) && items.length !== 1))
      throw Error(msg("请选择一份 YAML 和配套 HTML，或一个 ZIP"));
    if (
      (archive || yaml.length || items.some((f) => f.name.toLowerCase().endsWith(".zip"))) &&
      draft.dirty &&
      !(await ask({
        title: msg("放弃未保存的修改？"),
        description: msg("离开后，本次修改将丢失。取消可返回编辑器继续保存。"),
        action: msg("放弃修改"),
      }))
    )
      return;
    const zip = items.find(f => f.name.toLowerCase().endsWith(".zip"));
    if (zip) {
      const form = new FormData();
      form.append("files", zip);
      setText((await api.unpackDraft(tenant, form)).yaml);
    } else if (yaml.length) {
      setText(await yaml[0].text());
    } else if (archive) {
      setText(base.yaml);
    }
    setMode("merge");
    setFiles(items.filter((f) => !yaml.includes(f)));
    review.reset();
  };
  function downloadYaml() {
    const url = URL.createObjectURL(new Blob([text], { type: "text/yaml;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `${tenant}-tools.yaml`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }
  const fail = (err: Error) => toast.error(err.message);
  return (
    <section className="space-y-4">
      <div className="page-heading">
        <h1>
          {msg("配置迁移")} · {tenant}
          {draft.dirty && <small>{msg("未保存")}</small>}
        </h1>
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card className="gap-3 p-5">
          <h2 className="flex items-center gap-2"><Upload className="size-4 text-primary" />{msg("导入工作空间配置")}</h2>
          <p className="text-sm text-muted-foreground">{msg("选择 ZIP 或 YAML 与配套 HTML，预览后保存到当前草稿。发布后才会上线。")}</p>
          <div className="mt-auto flex flex-wrap gap-2">
          <Input
            id="import-files"
            type="file"
            multiple
            accept=".yaml,.yml,.html,.zip"
            className="hidden"
            disabled={busy}
            onChange={(e) => {
              setReading(true);
              void attach(Array.from(e.target.files ?? [])).catch(fail).finally(() => setReading(false));
              e.target.value = "";
            }}
          />
          <Button
            variant="outline"
            disabled={busy}
            onClick={() => document.getElementById("import-files")?.click()}
          >
            <Upload />
            {msg("选择文件")}
          </Button>
          </div>
        </Card>
        <Card className="gap-3 p-5">
          <h2 className="flex items-center gap-2"><Download className="size-4 text-primary" />{msg("导出工作空间 ZIP")}</h2>
          <p className="text-sm text-muted-foreground">{msg("包含已启用的数据源、工具、MCP-App 文件和端点工具列表。凭据脱敏，目标环境需核对连接和授权。")}</p>
          <div className="mt-auto flex flex-wrap gap-2">
            <Button variant="outline" disabled={busy || draft.dirty} onClick={() => void downloadWorkspace(tenant).catch(fail)}>
              <Download />{msg("已保存草稿")}
            </Button>
            <Button variant="outline" disabled={!live} onClick={() => live && void downloadWorkspace(tenant, live.version).catch(fail)}>
              <Download />{live ? msg("已发布") + " v" + live.version : msg("尚未发布版本")}
            </Button>
          </div>
        </Card>
      </div>
      <div className="page-heading">
        <h2>{msg("YAML 配置")}</h2>
        <div className="flex flex-wrap items-center gap-2">
          <Select disabled={busy} value={mode} onValueChange={value => { setMode(value); review.reset(); }}>
            <SelectTrigger aria-label={msg("保存方式")}><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="merge">{msg("合并 · 保留未列出的配置")}</SelectItem>
              <SelectItem value="replace">{msg("替换 · 删除未列出的配置")}</SelectItem>
            </SelectContent>
          </Select>
          <Button variant="ghost" disabled={busy} onClick={() => copyText(text)}><Copy />{msg("复制 YAML")}</Button>
          <Button variant="ghost" disabled={busy} onClick={downloadYaml}><Download />{msg("导出 YAML")}</Button>
          <Button variant="outline" disabled={busy} onClick={() => review.mutate(false)}>
            <Check />
            {msg("校验")}
          </Button>
          <Button disabled={!draft.dirty || busy} onClick={() => review.mutate(true)}>
            {msg("保存草稿")}
          </Button>
        </div>
      </div>
      <Card className="gap-0 overflow-hidden py-0">
        <div className="flex flex-wrap items-center gap-3 border-b px-4 py-2">
          <Label className="font-mono">
            {archive ? files[0].name : "tools.yaml"} · {base.revision.slice(0, 8)}
          </Label>
          {review.data && (
            <Badge variant="secondary" className="text-2xs text-emerald-700 dark:text-emerald-300">
              ✓ {msg("校验通过")}
            </Badge>
          )}
          <span className="hidden text-xs text-muted-foreground md:inline">
            {msg("MCP-App 资源默认自动关联，YAML 中可省略 path；工具通过 ui.resource 绑定")}
          </span>
          <Button
            size="sm"
            variant="ghost"
            className="ml-auto"
            disabled={busy}
            onClick={async () => {
              if (
                !draft.dirty ||
                (await ask({
                  title: msg("放弃未保存的修改？"),
                  description: msg("离开后，本次修改将丢失。取消可返回编辑器继续保存。"),
                  action: msg("放弃修改"),
                }))
              ) {
                review.reset();
                await refresh().catch(fail);
              }
            }}
          >
            <RefreshCw />
            {msg("刷新")}
          </Button>
        </div>
        {files.length > 0 && <p className="px-4 py-3 text-sm">{files.map((f) => f.name).join(" · ")}</p>}
        {review.error && (
          <Alert variant="destructive">
            <AlertDescription className="whitespace-pre-wrap">{review.error.message}</AlertDescription>
          </Alert>
        )}
        {review.data && (
          <Alert>
            <AlertDescription role="status">
              {msg("校验通过")} · {review.data.changes.length}
              {review.data.changes.map((c) => (
                <code key={c.kind + c.name}>
                  {c.action} {c.kind} {c.name}
                </code>
              ))}
            </AlertDescription>
          </Alert>
        )}
        <Editor
            language="yaml"
            theme={dark ? EDITOR_THEME.dark : EDITOR_THEME.light}
            height="max(360px, calc(100dvh - 475px))"
            value={text}
            onChange={(v) => {
              setText(v ?? "");
              review.reset();
            }}
            options={{
              readOnly: busy,
              automaticLayout: true,
              minimap: { enabled: false },
              scrollBeyondLastLine: false,
              fontSize: 14,
              lineHeight: 22,
            }}
          />
      </Card>
    </section>
  );
}
