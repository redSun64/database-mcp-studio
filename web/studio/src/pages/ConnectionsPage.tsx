import { msg, locale } from "@/lib/i18n";
import { englishSchemas } from "@/lib/schema-labels";
import { useDraft } from "@/hooks/use-draft";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { SourceItem } from "@toolbox-studio/shared";
import { AlertTriangle, CheckCircle2, KeyRound, Wrench, XCircle } from "lucide-react";
import { toast } from "sonner";
import { DynamicForm, formConfig } from "@/components/DynamicForm";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";

import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SourceIcon, SourcePicker } from "@/components/SourcePicker";
import { api } from "@/lib/api";

interface ConnectionsPageProps {
  tenant: string;
  item?: SourceItem;
  onCreateTool: (sourceName: string) => void;
}

function clearRedactedValues(obj: Record<string, unknown>): Record<string, unknown> {
  const next: Record<string, unknown> = {};
  for (const [key, val] of Object.entries(obj)) {
    if (val === "********") {
      next[key] = undefined;
    } else if (val && typeof val === "object" && !Array.isArray(val)) {
      next[key] = clearRedactedValues(val as Record<string, unknown>);
    } else {
      next[key] = val;
    }
  }
  return next;
}

export function ConnectionsPage({ tenant, item, onCreateTool }: ConnectionsPageProps) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const schemas = useQuery({ queryKey: ["schemas"], queryFn: api.getSchemas, select: locale === "en" ? englishSchemas : undefined });
  const sources = useQuery({ queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });

  const [choosing, setChoosing] = useState(!item);
  const [validate, setValidate] = useState(false);
  const [invalid, setInvalid] = useState(0);
  const [name, setName] = useState(item?.name ?? "");
  const [type, setType] = useState(item?.type ?? "");
  const [config, setConfig] = useState<Record<string, unknown>>(item?.config ?? {});
  const [editingName, setEditingName] = useState(item?.name);
  const draft = useDraft(JSON.stringify([name, type, config]));
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);
  const descriptor = schemas.data?.sources.find((s) => s.type === type);

  const choose = async (next: string) => {
    if (saveMut.isPending || testMut.isPending) return;
    if (next === type) { setChoosing(false); return; }
    if (Object.values(config).some(v => v !== undefined && v !== "") && !await ask({ title: msg("切换数据源类型？"), description: msg("当前连接参数将被清空，连接名称会保留。"), action: msg("切换类型") })) return;
    // Choosing a driver alone does not create a draft. Preserve any edits already made.
    draft.replace();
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
  const redactedFields = (descriptor?.fields ?? []).filter(f => config[f.name] === "********");
  const redacted = JSON.stringify(config).includes('"********"');
  const unlockRedacted = () => {
    const firstKey = redactedFields[0]?.name;
    setConfig(prev => clearRedactedValues(prev));
    setTestResult(null);
    if (firstKey) {
      requestAnimationFrame(() => document.getElementById("field-" + firstKey)?.focus());
    }
  };

  const [version, setVersion] = useState(item?.updatedAt ?? "new");
  const saveMut = useMutation({
    onMutate: draft.snapshot,
    mutationFn: () => {
      if (!editingName && sources.data?.some(s => s.name === name.trim())) throw new Error(msg("连接名称已存在，请使用其他名称"));
      return api.upsertSource(tenant, version, { ...payload(), enabled: item?.enabled ?? true });
    },
    onSuccess: (source, _, saved) => {
      setVersion(source.updatedAt ?? "new");
      draft.saved(saved);
      setEditingName(source.name);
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
    <div className={choosing ? "space-y-5" : "source-layout space-y-5"}>
      <div className="page-heading"><h1>{editingName || msg("新建数据源")} {draft.dirty && <small>{msg("未保存")}</small>}</h1>
        {editingName && <Button disabled={draft.dirty} onClick={() => onCreateTool(editingName)}><Wrench/>{msg("创建自定义工具")}</Button>}
      </div>
      {schemas.isError && <Alert variant="destructive">{msg("数据源类型读取失败")} <Button onClick={() => schemas.refetch()}>{msg("重试")}</Button></Alert>}
      {choosing && !schemas.isError && (schemas.isPending ? <p role="status">{msg("正在读取数据源类型…")}</p> :
        <SourcePicker sources={schemas.data?.sources ?? []} selected={type} choose={choose} />)}
      {!choosing && <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2"><SourceIcon type={type} />{descriptor?.label ?? type} {msg("连接配置")}
              {!editingName && <Button variant="link" size="sm" className="ml-auto" disabled={testMut.isPending || saveMut.isPending} onClick={() => setChoosing(true)}>{msg("更换类型")}</Button>}
            </CardTitle>
            <CardDescription>{msg("建议使用只读账号，保存前先测试连接。")}</CardDescription>
          </CardHeader>
          <CardContent><fieldset className="space-y-4" disabled={testMut.isPending || saveMut.isPending}>
            {redacted && (
              <Alert>
                <AlertTriangle className="size-4" />
                <AlertTitle>{msg("已保存的敏感凭据已脱敏保护")}</AlertTitle>
                <AlertDescription className="mt-1 flex flex-wrap items-center justify-between gap-2">
                  <span>
                    {redactedFields.length > 0
                      ? msg("如需测试连接或修改保存，请重新填写：{0}", redactedFields.map(f => f.title).join(msg("、")))
                      : msg("已保存的凭据已脱敏，测试或保存前请重新填写。")}
                  </span>
                  <Button type="button" size="sm" variant="outline" onClick={unlockRedacted}>
                    <KeyRound className="size-3.5" />
                    {msg("清空脱敏字段并填写")}
                  </Button>
                </AlertDescription>
              </Alert>
            )}
            <div className="space-y-1.5">
              <Label htmlFor="source-name">{msg("连接名称")}</Label>
              <Input
                id="source-name" required autoFocus={!editingName} aria-invalid={!!nameError} aria-describedby={nameError ? "name-error" : undefined} disabled={!!editingName || saveMut.isPending}
                value={name}
                onChange={(e) => { setName(e.target.value); setTestResult(null); }}
                placeholder={msg("例如：sales_db")}
                className="font-mono"
              />
              {nameError && <p id="name-error" role="alert" className="text-xs text-destructive">{nameError}</p>}
            </div>
            <DynamicForm connectionLayout invalid={invalid} validate={validate} key={type} fields={descriptor?.fields ?? []} value={config} onChange={next => { setConfig(next); setTestResult(null); }} />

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
      </Card>}
    </div>
  );
}
