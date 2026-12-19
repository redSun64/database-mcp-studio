import { msg, locale } from "@/lib/i18n";
import { englishCatalog } from "@/lib/schema-labels";
import { useDraft } from "@/hooks/use-draft";
import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { CatalogCapability, CatalogProduct, ObjectSchema, SourceItem, SourcePolicy } from "@toolbox-studio/shared";
import { AlertTriangle, CheckCircle2, KeyRound, Layers, RefreshCw, ShieldCheck, Wrench, XCircle } from "lucide-react";
import { toast } from "sonner";
import { DynamicForm, formConfig } from "@/components/DynamicForm";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { useConfirm } from "@/components/ConfirmProvider";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SourceIcon, SourcePicker, capabilityLabelText } from "@/components/SourcePicker";
import { api } from "@/lib/api";

const operations: CatalogCapability[] = ["probe", "schema", "query", "execute", "operate"];
const legacyJDBCKeys = ["java", "bridgeClasspath", "driverDir", "driverJar"];

interface ConnectionsPageProps {
  tenant: string;
  item?: SourceItem;
  onCreateTool: (sourceName: string) => void;
  onClose?: () => void;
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

function stripLegacyJDBC(obj: Record<string, unknown>): Record<string, unknown> {
  const next = { ...obj };
  for (const key of legacyJDBCKeys) delete next[key];
  return next;
}

function hasLegacyJDBC(obj: Record<string, unknown>): boolean {
  return legacyJDBCKeys.some((key) => key in obj);
}

function defaultsForProduct(product?: CatalogProduct): Record<string, unknown> {
  const config: Record<string, unknown> = {};
  for (const field of product?.fields ?? []) {
    if (field.default !== undefined) config[field.name] = field.default;
  }
  if (product?.defaultPort && config.port === undefined && product.fields.some((f) => f.name === "port")) {
    config.port = product.defaultPort;
  }
  return config;
}

function normalizePolicy(policy?: SourcePolicy) {
  return {
    readOnly: policy?.readOnly ?? false,
    allowedOperations: policy?.allowedOperations ?? [],
    deniedOperations: policy?.deniedOperations ?? [],
  };
}

function SchemaBrowser({ tenant, sourceName }: { tenant: string; sourceName: string }) {
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState("");
  const schema = useQuery({
    queryKey: ["source-schema", tenant, sourceName],
    queryFn: () => api.getSourceSchema(tenant, sourceName),
    enabled: open,
    retry: false,
  });
  const objects: ObjectSchema[] = useMemo(() => {
    const data = schema.data;
    if (!data) return [];
    const list = data.objects?.length ? data.objects : (data.tables ?? []).map((t) => ({
      name: t.name, namespace: t.namespace, type: t.type, columns: t.columns, indexes: t.indexes,
    }));
    const needle = filter.trim().toLowerCase();
    if (!needle) return list;
    return list.filter((item) =>
      [item.name, item.namespace ?? "", item.type, ...(item.columns ?? []).map((c) => c.name)]
        .join(" ").toLowerCase().includes(needle));
  }, [schema.data, filter]);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <Layers className="size-4" />{msg("结构浏览")}
          {schema.data?.model && <Badge variant="outline" className="text-2xs font-normal">{schema.data.model}</Badge>}
          <Button variant="outline" size="sm" className="ml-auto" onClick={() => setOpen((v) => !v)}>
            {open ? msg("收起结构") : msg("查看结构")}
          </Button>
          {open && <Button variant="ghost" size="icon" aria-label={msg("刷新结构")} disabled={schema.isFetching} onClick={() => void schema.refetch()}>
            <RefreshCw className={schema.isFetching ? "size-4 animate-spin" : "size-4"} />
          </Button>}
        </CardTitle>
        <CardDescription>{msg("直接读取数据源的实时表、集合、键、字段与索引，不执行用户 SQL。")}</CardDescription>
      </CardHeader>
      {open && <CardContent className="space-y-3">
        {schema.isPending && <p role="status" className="text-sm text-muted-foreground">{msg("正在读取结构…")}</p>}
        {schema.isError && <Alert variant="destructive"><AlertTriangle className="size-4" /><AlertTitle>{msg("结构读取失败")}</AlertTitle><AlertDescription>{schema.error.message}</AlertDescription></Alert>}
        {schema.data && !schema.data.supported && <Alert><AlertTriangle className="size-4" /><AlertTitle>{msg("该数据源不支持结构浏览")}</AlertTitle><AlertDescription>{schema.data.reason}</AlertDescription></Alert>}
        {schema.data?.supported && <>
          {!!objects.length && <Input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={msg("筛选表、集合或字段名")} className="max-w-sm" aria-label={msg("筛选结构")} />}
          {!objects.length && <p className="text-sm text-muted-foreground">{msg("暂无可显示的结构信息")}</p>}
          <div className="max-h-[420px] space-y-2 overflow-auto pr-1">
            {objects.map((obj) => {
              const key = `${obj.namespace ?? ""}.${obj.name}`;
              return <details key={key} className="rounded-md border px-3 py-2">
                <summary className="flex cursor-pointer flex-wrap items-center gap-2 text-sm">
                  <span className="font-mono font-medium">{obj.name}</span>
                  <Badge variant="secondary" className="text-2xs">{obj.type}</Badge>
                  {!!obj.columns?.length && <span className="text-xs text-muted-foreground">{obj.columns.length} {msg("列/字段")}</span>}
                  {!!obj.indexes?.length && <span className="text-xs text-muted-foreground">{obj.indexes.length} {msg("索引")}</span>}
                </summary>
                <div className="mt-2 space-y-2">
                  {!!obj.columns?.length && <div className="overflow-x-auto">
                    <table className="w-full text-xs">
                      <thead><tr className="border-b text-left text-muted-foreground">
                        <th className="py-1 pr-3 font-medium">{msg("列/字段")}</th>
                        <th className="py-1 pr-3 font-medium">{msg("类型")}</th>
                        <th className="py-1 pr-3 font-medium">{msg("可空")}</th>
                        <th className="py-1 font-medium">{msg("主键/索引")}</th>
                      </tr></thead>
                      <tbody>{obj.columns.map((col) => <tr key={col.name} className="border-b last:border-0">
                        <td className="py-1 pr-3 font-mono">{col.name}</td>
                        <td className="py-1 pr-3 font-mono text-muted-foreground">{col.type || "—"}</td>
                        <td className="py-1 pr-3">{col.nullable ? "YES" : "NO"}</td>
                        <td className="py-1">{col.primary ? "PK" : "—"}</td>
                      </tr>)}</tbody>
                    </table>
                  </div>}
                  {!!obj.indexes?.length && <div className="flex flex-wrap gap-1.5">
                    {obj.indexes.map((idx) => <Badge key={idx.name} variant="outline" className="text-[10px] font-normal">
                      {idx.name}{idx.primary ? " · PK" : idx.unique ? " · UNIQUE" : ""}{idx.columns?.length ? ` (${idx.columns.join(", ")})` : ""}
                    </Badge>)}
                  </div>}
                  {!obj.columns?.length && !obj.indexes?.length && <p className="text-xs text-muted-foreground">{msg("该对象没有可展示的字段或索引")}</p>}
                </div>
              </details>;
            })}
          </div>
        </>}
      </CardContent>}
    </Card>
  );
}

export function ConnectionsPage({ tenant, item, onCreateTool, onClose }: ConnectionsPageProps) {
  const ask = useConfirm();
  const qc = useQueryClient();
  const catalog = useQuery({ queryKey: ["catalog"], queryFn: () => api.getCatalog(), select: locale === "en" ? englishCatalog : undefined });
  const sources = useQuery({ queryKey: ["sources", tenant], queryFn: () => api.listSources(tenant) });

  const initialType = item?.productId ?? item?.type ?? "";
  const [choosing, setChoosing] = useState(!item);
  const [pickerSelection, setPickerSelection] = useState(item ? initialType : "");
  const [validate, setValidate] = useState(false);
  const [invalid, setInvalid] = useState(0);
  const [name, setName] = useState(item?.name ?? "");
  const [type, setType] = useState(initialType);
  const [config, setConfig] = useState<Record<string, unknown>>(item?.config ?? {});
  const [policy, setPolicy] = useState<SourcePolicy>(normalizePolicy(item?.policy));
  const [migrationConfirmed, setMigrationConfirmed] = useState(false);
  const [editingName, setEditingName] = useState(item?.name);
  const draft = useDraft(JSON.stringify([name, type, config, policy]));
  const [testResult, setTestResult] = useState<{ ok: boolean; msg: string } | null>(null);
  const descriptor = catalog.data?.products.find((p) => p.id === type);
  const legacyFields = hasLegacyJDBC(config);
  const migrationRequired = !!item?.migrationRequired || (!!editingName && legacyFields);

  const hasFormContent = () => draft.dirty || Object.values(config).some((v) => v !== undefined && v !== "" && v !== "********");

  const closePicker = async () => {
    if (type) {
      // Returning from "更换类型" preserves the existing form draft.
      setChoosing(false);
      return;
    }
    if (hasFormContent() && !await ask({ title: msg("放弃未保存的修改？"), description: msg("离开后，本次修改将丢失。取消可返回继续编辑。"), action: msg("放弃修改") })) return;
    onClose?.();
  };

  const nextFromPicker = async () => {
    const next = pickerSelection;
    if (!next) return;
    if (next === type) {
      setChoosing(false);
      return;
    }
    if (type && hasFormContent() && !await ask({ title: msg("切换数据源类型？"), description: msg("当前连接参数将被清空，连接名称会保留。"), action: msg("切换类型") })) return;
    draft.replace();
    setValidate(false);
    setInvalid(0);
    saveMut.reset();
    setType(next);
    setConfig(defaultsForProduct(catalog.data?.products.find((p) => p.id === next)));
    setPolicy(normalizePolicy(undefined));
    setTestResult(null);
    setMigrationConfirmed(false);
    setChoosing(false);
  };

  const duplicate = !editingName && sources.data?.some(s => s.name === name.trim());
  const nameError = duplicate ? msg("名称已存在，请换一个名称") : validate && !name.trim() ? msg("请填写连接名称") : "";
  const unavailable = !!descriptor && (!descriptor.installed || !descriptor.available);
  const blockedByMigration = migrationRequired && !migrationConfirmed;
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
  const payload = () => ({
    name: name.trim(),
    type,
    productId: type,
    config: formConfig(descriptor?.fields ?? [], migrationRequired ? stripLegacyJDBC(config) : config),
    policy,
    migrateLegacyJdbc: migrationConfirmed ? true : undefined,
  });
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
  const migrateLegacy = () => {
    setConfig((prev) => stripLegacyJDBC(prev));
    setMigrationConfirmed(true);
    setTestResult(null);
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
      setMigrationConfirmed(false);
      qc.invalidateQueries({ queryKey: ["source-schema", tenant, source.name] });
      qc.invalidateQueries({ queryKey: ["sources", tenant] });
      toast.success(msg("数据源「{0}」已保存", name));
    },
    onError: (err: Error) => toast.error(msg("保存失败：{0}", err.message)),
  });

  const testMut = useMutation({
    mutationFn: () => api.testSource(tenant, { name: payload().name, type, config: payload().config }),
    onSuccess: (res) => {
      setTestResult({
        ok: res.ok,
        msg: res.ok ? msg("连通性测试通过，数据库可正常响应。") : res.error ?? msg("连接失败"),
      });
    },
    onError: (err: Error) => setTestResult({ ok: false, msg: err.message }),
  });

  const togglePolicyOp = (field: "allowedOperations" | "deniedOperations", op: CatalogCapability) => {
    setPolicy((prev) => {
      const current = prev[field] ?? [];
      const next = current.includes(op) ? current.filter((v) => v !== op) : [...current, op];
      return { ...prev, [field]: next };
    });
    setTestResult(null);
  };

  if (choosing) {
    return (
      <div className="conn-picker-page">
        <div className="page-heading">
          <h1>{msg("新建连接")}</h1>
          <Button variant="outline" size="sm" onClick={() => void closePicker()}>{msg("返回")}</Button>
        </div>
        {catalog.isError ? (
          <Alert variant="destructive">
            {msg("数据源类型读取失败")} <Button onClick={() => catalog.refetch()}>{msg("重试")}</Button>
          </Alert>
        ) : catalog.isPending ? (
          <p role="status">{msg("正在读取数据源类型…")}</p>
        ) : (
          <SourcePicker
            products={catalog.data?.products ?? []}
            categories={catalog.data?.categories ?? []}
            selected={pickerSelection}
            onSelect={setPickerSelection}
            onNext={() => void nextFromPicker()}
          />
        )}
      </div>
    );
  }

  return (
    <div className="source-layout space-y-5">
      <div className="page-heading"><h1>{editingName || msg("新建数据源")} {draft.dirty && <small>{msg("未保存")}</small>}</h1>
        {editingName && <Button disabled={draft.dirty} onClick={() => onCreateTool(editingName)}><Wrench/>{msg("创建自定义工具")}</Button>}
      </div>
      {catalog.isError && <Alert variant="destructive">{msg("数据源类型读取失败")} <Button onClick={() => catalog.refetch()}>{msg("重试")}</Button></Alert>}
      <Card>
        <CardHeader>
          <CardTitle className="flex flex-wrap items-center gap-2"><SourceIcon type={type} />{descriptor?.label ?? type} {msg("连接配置")}
            {descriptor && <Badge variant="outline" className="text-2xs font-normal">{descriptor.driver}</Badge>}
            {!editingName && <Button variant="link" size="sm" className="ml-auto" disabled={testMut.isPending || saveMut.isPending}
              onClick={() => { setPickerSelection(type); setChoosing(true); }}>{msg("更换类型")}</Button>}
          </CardTitle>
          <CardDescription>{descriptor?.description || msg("建议使用只读账号，保存前先测试连接。")}</CardDescription>
          {!migrationRequired && descriptor && <div className="flex flex-wrap gap-1.5 pt-1">
            {descriptor.capabilities.map((cap) => <Badge key={cap} variant="secondary" className="text-2xs font-normal">{capabilityLabelText(cap)}</Badge>)}
          </div>}
        </CardHeader>
        <CardContent><fieldset className="space-y-4" disabled={testMut.isPending || saveMut.isPending}>
          {descriptor && !descriptor.installed && <Alert variant="destructive">
            <AlertTriangle className="size-4" />
            <AlertTitle>{msg("未安装")}</AlertTitle>
            <AlertDescription>{msg("当前版本未包含该驱动，请等待后续版本提供。")}</AlertDescription>
          </Alert>}
          {descriptor && descriptor.installed && !descriptor.available && !migrationRequired && <Alert variant="destructive">
            <AlertTriangle className="size-4" />
            <AlertTitle>{msg("驱动不可用")}</AlertTitle>
            <AlertDescription>{descriptor.unavailableReason || msg("当前部署未安装所需驱动组件。")}</AlertDescription>
          </Alert>}
          {migrationRequired && <Alert variant="destructive">
            <AlertTriangle className="size-4" />
            <AlertTitle>{msg("需要管理员迁移旧 JDBC 配置")}</AlertTitle>
            <AlertDescription className="space-y-2">
              <p>{item?.migrationReason || msg("该 JDBC 数据源包含旧版启动参数（java/bridgeClasspath/driverDir/driverJar），已改由部署管理员控制；请管理员确认迁移后再保存。")}</p>
              {!migrationConfirmed
                ? <Button type="button" size="sm" variant="outline" onClick={migrateLegacy}>{msg("迁移旧配置")}</Button>
                : <p role="status">{msg("旧启动参数已从表单移除，请重新填写连接配置并保存。")}</p>}
            </AlertDescription>
          </Alert>}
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
              disabled={testMut.isPending || redacted || !descriptor || unavailable || blockedByMigration}
            >
              {testMut.isPending ? msg("测试中...") : msg("测试连接")}
            </Button>
            <Button onClick={() => submit(false)} disabled={saveMut.isPending || redacted || !descriptor || unavailable || blockedByMigration}>
              {saveMut.isPending ? msg("保存中...") : msg("保存数据源")}
            </Button>
          </div>
        </fieldset></CardContent>
      </Card>
      {descriptor && !unavailable && !migrationRequired && <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2"><ShieldCheck className="size-4" />{msg("操作策略")}</CardTitle>
          <CardDescription>{msg("设置 Studio 可以通过此连接执行哪些操作。允许项留空时默认开放驱动支持的操作，勾选后只开放所选项。禁止项优先，数据库账号权限仍然生效。")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <label className="flex items-start gap-2.5 text-sm">
            <Checkbox checked={!!policy.readOnly} onCheckedChange={(v) => setPolicy((prev) => ({ ...prev, readOnly: v === true }))} />
            <span>
              <span className="font-medium">{msg("只读数据源")}</span>
              <span className="block text-xs text-muted-foreground">{msg("仅允许连接测试、结构浏览与可证明只读的查询；禁止自由 SQL 和非 SQL 操作。")}</span>
            </span>
          </label>
          <div className="grid gap-3 md:grid-cols-2">
            <div className="rounded-md border p-3">
              <div className="mb-2 text-xs font-medium">{msg("仅允许以下操作（可留空）")}</div>
              <div className="flex flex-wrap gap-3">
                {operations.map((op) => {
                  const supported = descriptor.capabilities.includes(op);
                  const blockedReadOnly = !!policy.readOnly && (op === "execute" || op === "operate");
                  return <label key={op} className={"flex items-center gap-1.5 text-xs " + ((!supported || blockedReadOnly) ? "opacity-50" : "")}>
                    <Checkbox
                      disabled={!supported || blockedReadOnly}
                      checked={(policy.allowedOperations ?? []).includes(op)}
                      onCheckedChange={() => togglePolicyOp("allowedOperations", op)}
                    />
                    <span>{capabilityLabelText(op)}</span>
                  </label>;
                })}
              </div>
            </div>
            <div className="rounded-md border p-3">
              <div className="mb-2 text-xs font-medium">{msg("禁止的操作")}</div>
              <div className="flex flex-wrap gap-3">
                {operations.map((op) => {
                  const supported = descriptor.capabilities.includes(op);
                  return <label key={op} className={"flex items-center gap-1.5 text-xs " + (!supported ? "opacity-50" : "")}>
                    <Checkbox
                      disabled={!supported}
                      checked={(policy.deniedOperations ?? []).includes(op)}
                      onCheckedChange={() => togglePolicyOp("deniedOperations", op)}
                    />
                    <span>{capabilityLabelText(op)}</span>
                  </label>;
                })}
              </div>
            </div>
          </div>
          {item?.effectiveOperations && <p className="text-xs text-muted-foreground">
            {msg("当前生效操作：")}{item.effectiveOperations.length ? item.effectiveOperations.map(capabilityLabelText).join(msg("、")) : msg("无")}
          </p>}
        </CardContent>
      </Card>}
      {editingName && !migrationRequired && <SchemaBrowser tenant={tenant} sourceName={editingName} />}
    </div>
  );
}
