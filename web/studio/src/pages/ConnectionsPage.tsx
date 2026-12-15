import { msg, locale } from "@/lib/i18n";
import { englishSchemas } from "@/lib/schema-labels";
import { sampleQuery, relationType } from "@/lib/sql";
import { useDraft } from "@/hooks/use-draft";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { SourceItem, TableSchema } from "@toolbox-studio/shared";
import { CheckCircle2, Table2, Wrench, XCircle } from "lucide-react";
import { toast } from "sonner";
import { DynamicForm, formConfig } from "@/components/DynamicForm";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";

import { Badge } from "@/components/ui/badge";
import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ScrollArea } from "@/components/ui/scroll-area";
import { SourceIcon, SourcePicker } from "@/components/SourcePicker";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api } from "@/lib/api";

interface ConnectionsPageProps {
  tenant: string;
  item?: SourceItem;
  onCreateToolFromTable?: (sourceName: string, sql: string) => void;
}

export function ConnectionsPage({ tenant, item, onCreateToolFromTable }: ConnectionsPageProps) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const schemas = useQuery({ queryKey: ["schemas"], queryFn: api.getSchemas, select: locale === "en" ? englishSchemas : undefined });
  const sources = useQuery({ queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });

  const [choosing, setChoosing] = useState(!item);
  const [validate, setValidate] = useState(false);
  const [invalid, setInvalid] = useState(0);
  const [name, setName] = useState(item?.name ?? "");
  const [type, setType] = useState(item?.type ?? "sqlite");
  const [config, setConfig] = useState<Record<string, unknown>>(item?.config ?? { database: "" });
  const [editingName, setEditingName] = useState(item?.name);
  const draft = useDraft(JSON.stringify([name, type, config]));
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);
  const [missingDatabase, setMissingDatabase] = useState(item?.type === "mysql" && !String(item.config?.database ?? "").trim());
  const [selectedSchemaSrc, setSelectedSchemaSrc] = useState<string | null>(missingDatabase ? null : item?.name ?? null);

  const browse = ["sqlite", "postgres", "mysql"].includes(type);
  const schemaQuery = useQuery({
    queryKey: ["source-schema", tenant, selectedSchemaSrc],
    queryFn: () => api.getSourceSchema(tenant, selectedSchemaSrc!),
    enabled: browse && !!selectedSchemaSrc,
  });

  const descriptor = schemas.data?.sources.find((s) => s.type === type);

  const choose = async (next: string) => {
    if (saveMut.isPending || testMut.isPending) return;
    if (next === type) { setChoosing(false); return; }
    if (Object.values(config).some(v => v !== undefined && v !== "") && !await ask({ title: msg("切换数据源类型？"), description: msg("当前连接参数将被清空，连接名称会保留。"), action: msg("切换类型") })) return;
    setChoosing(false);
    setValidate(false);
    saveMut.reset();
    setType(next);
    setConfig({});
    setTestResult(null);
  };
  const duplicate = !editingName && sources.data?.some(s => s.name === name.trim());
  const nameError = duplicate ? msg("名称已存在，请换一个名称") : validate && !name.trim() ? msg("请填写连接名称") : "";
  const submit = (test: boolean) => {
    setValidate(true);
    try {
      if (duplicate || !name.trim()) { document.getElementById("source-name")?.focus(); return; }
      payload();
      if (test) testMut.mutate();
      else saveMut.mutate();
    } catch {
      setInvalid(n => n + 1);
      setTestResult(null);
      requestAnimationFrame(() => document.querySelector<HTMLElement>("[aria-invalid=true]")?.focus());
    }
  };
  const payload = () => ({ name: name.trim(), type, config: formConfig(descriptor?.fields ?? [], config) });
  const redacted = JSON.stringify(config).includes('"********"');

  const saveMut = useMutation({
    onMutate: draft.snapshot,
    mutationFn: () => {
      if (!editingName && sources.data?.some(s => s.name === name.trim())) throw new Error(msg("连接名称已存在，请使用其他名称"));
      return api.upsertSource(tenant, { ...payload(), enabled: item?.enabled ?? true });
    },
    onSuccess: (source, _, saved) => {
      draft.saved(saved);
      setEditingName(source.name);
      setMissingDatabase(false);
      setSelectedSchemaSrc(source.name);
      qc.invalidateQueries({ queryKey: ["source-schema", tenant, source.name] });
      qc.invalidateQueries({ queryKey: ["sources", tenant] });
      toast.success(msg("数据源「{0}」已保存", name));
    },
    onError: (err: Error) => toast.error(msg("保存失败：{0}", err.message)),
  });

  const testMut = useMutation({
    mutationFn: () => api.testSource(tenant, payload()),
    onSuccess: (res) => {
      setTestResult({
        ok: res.ok,
        msg: res.ok ? msg("连通性测试通过，数据库可正常响应。") : res.error ?? msg("连接失败"),
      });
    },
    onError: (err: Error) => setTestResult({ ok: false, msg: err.message }),
  });

  return (
    <div className="space-y-5">
      <div className="page-heading"><h1>{editingName || msg("新建数据源")} {draft.dirty && <small>{msg("未保存")}</small>}</h1>
        {editingName && <Button disabled={draft.dirty} onClick={() => onCreateToolFromTable?.(editingName, "")}><Wrench/>{msg("创建自定义工具")}</Button>}
      </div>
      {schemas.isError && <Alert variant="destructive">{msg("数据源类型读取失败")} <Button onClick={() => schemas.refetch()}>{msg("重试")}</Button></Alert>}
      {choosing && !schemas.isError && (schemas.isPending ? <p role="status">{msg("正在读取数据源类型…")}</p> :
        <SourcePicker sources={schemas.data?.sources ?? []} selected={type} choose={choose} />)}
      {!choosing && <div className="source-layout">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2"><SourceIcon type={type} />{descriptor?.label ?? type} {msg("连接配置")}
              {!editingName && <Button variant="link" size="sm" className="ml-auto" disabled={testMut.isPending || saveMut.isPending} onClick={() => setChoosing(true)}>{msg("更换类型")}</Button>}
            </CardTitle>
            <CardDescription>{msg("建议使用只读账号，保存前先测试连接。")}</CardDescription>
          </CardHeader>
          <CardContent><fieldset className="space-y-4" disabled={testMut.isPending || saveMut.isPending}>
            <div className="space-y-1.5">
              <Label htmlFor="source-name">{msg("连接名称")}</Label>
              <Input
                id="source-name" autoFocus={!editingName} aria-invalid={!!nameError} aria-describedby={nameError ? "name-error" : undefined} disabled={!!editingName || saveMut.isPending}
                value={name}
                onChange={(e) => { setName(e.target.value); setTestResult(null); }}
                placeholder={msg("例如：sales_db")}
                className="font-mono"
              />
              {nameError && <p id="name-error" role="alert" className="text-xs text-destructive">{nameError}</p>}
            </div>
            <DynamicForm invalid={invalid} validate={validate} key={type} fields={descriptor?.fields ?? []} value={config} onChange={next => { setConfig(next); setTestResult(null); }} />

            {redacted && <p role="status" className="text-sm text-destructive">{msg("已保存的凭据已脱敏，测试或保存前请重新填写。仅浏览表结构无需填写。")}</p>}
            {testResult && (
              <Alert variant={testResult.ok ? "default" : "destructive"}>
                {testResult.ok ? <CheckCircle2 className="size-4" /> : <XCircle className="size-4" />}
                <AlertTitle>{testResult.ok ? msg("连接成功") : msg("连接失败")}</AlertTitle>
                <AlertDescription>{testResult.msg}</AlertDescription>
              </Alert>
            )}

            {saveMut.isError && <p role="alert" className="text-sm text-destructive">{msg("保存失败，")}{saveMut.error.message}</p>}
            <div className="form-actions">
              <Button
                variant="outline"
                onClick={() => submit(true)}
                disabled={testMut.isPending || redacted || !descriptor}
              >
                {testMut.isPending ? msg("测试中...") : msg("测试连接")}
              </Button>
              <Button onClick={() => submit(false)} disabled={saveMut.isPending || redacted || !descriptor}>
                {saveMut.isPending ? msg("保存中...") : msg("保存数据源")}
              </Button>
            </div>
          </fieldset></CardContent>
        </Card>

        {!editingName && <aside className="source-capabilities">
          <h2>{msg("可创建的自定义工具")}</h2>
          {schemas.data?.tools.filter(t => t.sourceType === type).map(t => <div key={t.type}>{t.label}<code>{t.type}</code></div>)}
          {browse && <p>{msg("保存连接后可浏览表结构，按表生成查询。")}</p>}
          {!!schemas.data?.prebuiltTools?.[type]?.length && <p>{msg("另有 {0} 个预置工具，可在端点中直接授权。", schemas.data.prebuiltTools[type].length)}</p>}
        </aside>}
        {editingName && <div className="min-w-0 space-y-4">
          {!browse && <section className="sheet-list drivers"><h2>{msg("可用的工具类型")}</h2>
            {schemas.data?.tools.filter(t => t.sourceType === type).map(t => <div key={t.type} className="flex justify-between gap-3 border-t py-3 text-sm"><b>{t.label}</b><code>{t.type}</code></div>)}
          </section>}
          {browse && !selectedSchemaSrc && (
            <div className="empty sheet-list">
              <Table2 />
              {missingDatabase ? msg("请填写数据库名称并保存连接，再浏览表结构。") : <Button onClick={() => setSelectedSchemaSrc(editingName)}>{msg("浏览表结构")}</Button>}
            </div>
          )}
          {browse && selectedSchemaSrc && (
            <Card>
              <CardHeader className="flex flex-row items-center justify-between">
                <div>
                  <CardTitle className="text-base">
                    {msg("Schema 浏览器：")}<code className="font-mono text-sm">{selectedSchemaSrc}</code>
                  </CardTitle>
                  <CardDescription>{msg("来自已保存的连接 · 选择表生成 SQL 工具")}</CardDescription>
                </div>
                <Button size="sm" variant="ghost" onClick={() => setSelectedSchemaSrc(null)}>
                  {msg("收起")}
                </Button>
              </CardHeader>
              <CardContent>
                {schemaQuery.isLoading ? (
                  <p className="text-xs text-muted-foreground">{msg("正在探测数据库结构...")}</p>
                ) : schemaQuery.error ? (
                  <Alert variant="destructive">
                    <AlertDescription>{(schemaQuery.error as Error).message}</AlertDescription>
                  </Alert>
                ) : !schemaQuery.data?.supported ? (
                  <p className="text-xs text-muted-foreground">
                    {msg("该数据源类型暂不支持自动 Schema 自省。")}
                  </p>
                ) : (schemaQuery.data.tables ?? []).length === 0 ? (
                  <p className="text-xs text-muted-foreground">{msg("未发现任何数据表或视图。")}</p>
                ) : (
                  <ScrollArea className="[&_[data-slot=scroll-area-viewport]]:max-h-[min(58vh,620px)] [&_[data-slot=scroll-area-viewport]>div]:!block">
                    <div className="space-y-4">
                      {(schemaQuery.data.tables ?? []).map((tbl: TableSchema) => (
                        <div key={tbl.name} className="rounded-lg border">
                          <div className="flex items-center justify-between border-b bg-muted/40 px-3 py-2">
                            <div className="flex items-center gap-2">
                              <Table2 className="size-3.5" />
                              <span className="font-mono text-xs font-semibold">{tbl.name}</span>
                              <Badge variant="outline" className="text-[10px]">
                                {relationType(tbl.type)}
                              </Badge>
                            </div>
                            {onCreateToolFromTable && (
                              <Button
                                size="sm"
                                variant="secondary"
                                className="h-7 text-xs"
                                onClick={() => onCreateToolFromTable(selectedSchemaSrc,
                                  sampleQuery(tbl.name, sources.data?.find(s => s.name === selectedSchemaSrc)?.type)
                                )}
                              >
                                <Wrench className="size-3" />
                                {msg("创建 SQL 工具")}
                              </Button>
                            )}
                          </div>
                          <Table>
                            <TableHeader>
                              <TableRow>
                                <TableHead className="h-8 text-xs">{msg("字段名")}</TableHead>
                                <TableHead className="h-8 text-xs">{msg("类型")}</TableHead>
                                <TableHead className="h-8 text-xs">{msg("约束")}</TableHead>
                              </TableRow>
                            </TableHeader>
                            <TableBody>
                              {(tbl.columns ?? []).map((c) => (
                                <TableRow key={c.name}>
                                  <TableCell className="py-1.5 font-mono text-xs">{c.name}</TableCell>
                                  <TableCell className="py-1.5 font-mono text-xs text-muted-foreground">
                                    {c.type || "any"}
                                  </TableCell>
                                  <TableCell className="py-1.5">
                                    <div className="flex gap-1">
                                      {c.primary && <Badge className="text-[10px]">PK</Badge>}
                                      {!c.nullable && (
                                        <Badge variant="outline" className="text-[10px]">
                                          NOT NULL
                                        </Badge>
                                      )}
                                    </div>
                                  </TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </div>
                      ))}
                    </div>
                  </ScrollArea>
                )}
              </CardContent>
            </Card>
          )}
        </div>}
      </div>}
    </div>
  );
}
