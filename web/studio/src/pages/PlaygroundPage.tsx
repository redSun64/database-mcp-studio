import { msg, locale } from "@/lib/i18n";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Play, RefreshCw, Rocket, Terminal } from "lucide-react";
import { toast } from "sonner";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { Arguments, parseArgs, schemaFields } from "@/components/Arguments";
import { ToolResult } from "@/components/ToolResult";
import { copyText } from "@/lib/workspace";

interface ListedTool {
  name: string;
  description?: string;
  inputSchema?: Record<string, unknown>;
  _meta?: { ui?: { resourceUri?: string } };
}

export function PlaygroundPage({
  tenant,
  initialSlug,
  liveEndpoints,
  onPublish,
}: {
  tenant: string;
  initialSlug: string;
  liveEndpoints?: Set<string>;
  onPublish?: () => void;
}) {
  const [slug, setSlug] = useState(initialSlug);
  return <Session key={slug} tenant={tenant} slug={slug} setSlug={setSlug} liveEndpoints={liveEndpoints} onPublish={onPublish} />;
}

function Session({
  tenant,
  slug,
  setSlug,
  liveEndpoints,
  onPublish,
}: {
  tenant: string;
  slug: string;
  setSlug: (slug: string) => void;
  liveEndpoints?: Set<string>;
  onPublish?: () => void;
}) {
  const endpoints = useQuery({ queryKey: ["endpoints", tenant], queryFn: () => api.listEndpoints(tenant) });
  const unpublished = !!slug && !!liveEndpoints && !liveEndpoints.has(slug);
  const [loading, setLoading] = useState(!!slug && !unpublished);
  const [selectedTool, setSelectedTool] = useState("");
  const [argsText, setArgsText] = useState("{}");
  const [token, setToken] = useState("");
  const [toolsList, setToolsList] = useState<ListedTool[]>([]);
  const [elapsed, setElapsed] = useState<number | null>(null);
  const [output, setOutput] = useState<unknown>(null);
  const result = (output as { result?: { structuredContent?: unknown; content?: unknown } } | null)?.result;
  const preview = useRef<HTMLIFrameElement>(null);
  const sendLanguage = () => preview.current?.contentWindow?.postMessage({ method: "studio/language", locale }, "*");
  useEffect(() => { sendLanguage(); }, [locale]);
  const [uiHtml, setUiHtml] = useState<string | null>(null);
  const [errMsg, setErrMsg] = useState<string | null>(null);

  useEffect(() => {
    if (!slug && endpoints.data && endpoints.data.length > 0) {
      const preferred = endpoints.data.find(ep => liveEndpoints?.has(ep.slug)) ?? endpoints.data[0];
      setSlug(preferred.slug);
    }
  }, [endpoints.data, slug, setSlug, liveEndpoints]);

  useEffect(() => {
    if (!slug || unpublished) {
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    api
      .playgroundCall(tenant, slug, { jsonrpc: "2.0", id: 1, method: "tools/list", params: {} })
      .then((res) => {
        if (cancelled) return;
        if (res?.error) throw new Error(JSON.stringify(res.error));
        const list = (res?.result as { tools?: ListedTool[] })?.tools ?? [];
        setToolsList(list);
        if (list.length > 0) setSelectedTool(list[0].name);
      })
      .catch((error: Error) => {
        if (!cancelled) setErrMsg(msg("无法获取工具，请检查端点是否已发布：") + error.message);
      })
      .finally(() => { if (!cancelled) setLoading(false); });
    return () => {
      cancelled = true;
    };
  }, [tenant, slug, unpublished]);

  const callEndpoint = async (method: string, params: Record<string, unknown>) => {
    const rpcPayload = { jsonrpc: "2.0", id: Date.now(), method, params };
    if (token.trim()) {
      const resp = await fetch(`/mcp/${tenant}/${slug}`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${token.trim()}`,
        },
        body: JSON.stringify(rpcPayload),
      });
      if (!resp.ok) throw new Error(msg("端点请求失败：HTTP ") + resp.status);
      return resp.json();
    }
    return api.playgroundCall(tenant, slug, rpcPayload);
  };

  const listMut = useMutation({
    onMutate: () => {
      setOutput(null);
      setUiHtml(null);
      setToolsList([]);
      setErrMsg(null);
      setElapsed(null);
      setArgsText("{}");
      setSelectedTool("");
    },
    mutationFn: () => callEndpoint("tools/list", {}),
    onSuccess: (res) => {
      setErrMsg(null);
      if (res?.error) {
        setErrMsg(JSON.stringify(res.error));
        return;
      }
      const list = (res?.result as { tools?: ListedTool[] })?.tools ?? [];
      setToolsList(list);
      if (list.length > 0) {
        setSelectedTool(list[0].name);
      }
      setOutput(res);
      toast.success(msg("已获取 {0} 个可用工具", list.length));
    },
    onError: (e: Error) => {
      setErrMsg(e.message);
      toast.error(msg("拉取失败：{0}", e.message));
    },
  });

  const invokeMut = useMutation({
    onMutate: () => {
      setUiHtml(null);
      setOutput(null);
      setErrMsg(null);
      setElapsed(null);
    },
    mutationFn: async () => {
      const args = parseArgs(argsText);
      const missing = schemaFields(activeToolObj?.inputSchema).find(f => f.required && !Object.hasOwn(args, f.name));
      if (missing) throw new Error(msg("请填写必填参数：") + missing.name);
      const start = performance.now();
      const res = await callEndpoint("tools/call", { name: selectedTool, arguments: args });
      const toolMeta = toolsList.find((t) => t.name === selectedTool);
      const uri = toolMeta?._meta?.ui?.resourceUri;
      setElapsed(Math.round(performance.now() - start));
      if (uri && !res?.error && !res?.result?.isError) {
        try {
          const uiRes = await callEndpoint("resources/read", { uri });
          const html = uiRes?.result?.contents?.[0]?.text;
          if (!html) throw new Error("empty resource");
          setUiHtml(html);
        } catch {
          toast.warning(msg("工具已执行，但未能读取关联的 App"));
        }
      }
      return res;
    },
    onSuccess: (res) => {
      if (res?.error || res?.result?.isError) {
        setErrMsg(res.error?.message || res.result?.content?.[0]?.text || msg("工具调用失败"));
        toast.error(msg("工具调用失败"));
      } else {
        setErrMsg(null);
        toast.success(msg("工具「{0}」调用成功", selectedTool));
      }
      setOutput(res);
    },
    onError: (e: Error) => {
      setErrMsg(e.message);
      toast.error(msg("调用失败：{0}", e.message));
    },
  });

  const activeToolObj = toolsList.find((t) => t.name === selectedTool);

  return (
    <div className="space-y-6">
      <div className="page-heading">
        <h1>{msg("端点调试")}</h1>
        <div className="flex gap-2">
        <Button variant="outline" disabled={!selectedTool} onClick={() => {
          try {
            const params = { name: selectedTool, arguments: parseArgs(argsText) };
            copyText(JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params }, null, 2));
          } catch (e) { toast.error((e as Error).message); }
        }}>{msg("复制请求")}</Button>
        {!!output && <Button variant="outline" onClick={() => copyText(JSON.stringify(output, null, 2))}>{msg("复制响应")}</Button>}
        </div>
      </div>

      <div className="debug-layout">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Terminal className="size-4" />
              {msg("请求构造器")}
            </CardTitle>
            <CardDescription>{msg("Token 留空时默认使用控制台管理员直连预览")}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-1.5">
              <Label>{msg("目标端点")}</Label>
              {endpoints.isSuccess && !endpoints.data?.length && <p className="text-xs">{msg("请先配置并发布 MCP 端点。")}</p>}
              <div className="flex gap-2">
                <Select value={slug} disabled={invokeMut.isPending || listMut.isPending} onValueChange={setSlug}>
                  <SelectTrigger aria-label={msg("目标端点")} className="min-w-0 flex-1">
                    <SelectValue placeholder={msg("选择端点...")} />
                  </SelectTrigger>
                  <SelectContent>
                    {(endpoints.data ?? []).map((ep) => {
                      const epLive = !liveEndpoints || liveEndpoints.has(ep.slug);
                      return (
                        <SelectItem key={ep.id} value={ep.slug}>
                          {ep.slug} ({ep.authMode === "token" ? msg("Token 鉴权") : msg("公开")}{!epLive ? " · " + msg("未上线") : ""})
                        </SelectItem>
                      );
                    })}
                  </SelectContent>
                </Select>
                <Button
                  variant="outline"
                  onClick={() => listMut.mutate()}
                  disabled={!slug || unpublished || loading || listMut.isPending || invokeMut.isPending}
                >
                  <RefreshCw className={`size-4 ${listMut.isPending ? "animate-spin" : ""}`} />
                  {loading || listMut.isPending ? msg("获取中…") : msg("拉取工具")}
                </Button>
              </div>
            </div>

            {unpublished ? (
              <div className="space-y-3 rounded-lg border border-dashed bg-muted/40 p-4 text-xs text-muted-foreground">
                <p>{msg("该端点尚未发布上线，发布后即可在此拉取工具并在线调试。")}</p>
                {onPublish && (
                  <Button size="sm" onClick={onPublish}>
                    <Rocket className="size-3.5" />
                    {msg("发布上线")}
                  </Button>
                )}
              </div>
            ) : (
              <>
                <details className="space-y-2">
                  <summary className="cursor-pointer text-sm">{token.trim() ? msg("使用端点 Token") : msg("端点 Bearer Token（可选）")}</summary>
                  <Label className="sr-only" htmlFor="pg-token">{msg("端点 Bearer Token（可选）")}</Label>
                  <Input
                    id="pg-token"
                    type="password"
                    value={token}
                    disabled={invokeMut.isPending || listMut.isPending || loading}
                    onChange={e => {
                      setToken(e.target.value);
                      setToolsList([]);
                      setSelectedTool("");
                      setUiHtml(null);
                      setElapsed(null);
                      setErrMsg(null);
                      setOutput(null);
                      setArgsText("{}");
                    }}
                    placeholder="tbs_..."
                    className="font-mono text-xs"
                  />
                </details>

                <div className="space-y-1.5">
                  <Label>{msg("选择工具 (")}{toolsList.length})</Label>
                  <Select value={selectedTool} disabled={invokeMut.isPending} onValueChange={value => {
                    setSelectedTool(value);
                    setElapsed(null);
                    setArgsText("{}");
                    setOutput(null);
                    setUiHtml(null);
                    setErrMsg(null);
                  }}>
                    <SelectTrigger aria-label={msg("选择工具")} className="w-full">
                      <SelectValue placeholder={loading ? msg("读取中…") : msg("点击「拉取工具」获取列表")} />
                    </SelectTrigger>
                    <SelectContent>
                      {toolsList.map((t) => (
                        <SelectItem key={t.name} value={t.name}>
                          {t.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {activeToolObj?.description && (
                    <details key={selectedTool} className="text-xs">
                      <summary className="cursor-pointer font-medium">{msg("工具说明")}</summary>
                      <p className="mt-2 whitespace-pre-wrap break-words leading-5 text-muted-foreground">{activeToolObj.description}</p>
                    </details>
                  )}
                </div>
                <Arguments fields={schemaFields(activeToolObj?.inputSchema)} raw={argsText} setRaw={setArgsText} />

                <Button
                  className="w-full"
                  onClick={() => invokeMut.mutate()}
                  disabled={!slug || !selectedTool || invokeMut.isPending}
                >
                  <Play className="size-4" />
                  {invokeMut.isPending ? msg("调用中...") : msg("调用工具")}
                </Button>
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <Tabs key={uiHtml ? "preview" : output ? "result" : "empty"} defaultValue="result">
            <CardHeader className="pb-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <CardTitle className="text-base">{msg("调用响应")} {elapsed !== null && <Badge variant="secondary">{elapsed} ms</Badge>}</CardTitle>
                  <CardDescription className="font-mono text-xs">
                    POST /mcp/{tenant}/{slug || "<endpoint>"}
                  </CardDescription>
                </div>
                <div className="flex items-center gap-2">
                  {!!output && <TabsList variant="line">
                    <TabsTrigger value="result">{msg("结果")}</TabsTrigger>
                    <TabsTrigger value="response">{msg("原始报文")}</TabsTrigger>
                    {uiHtml && <TabsTrigger value="app">{msg("App 预览")}</TabsTrigger>}
                  </TabsList>}
                </div>
              </div>
            </CardHeader>
            <CardContent className="pt-2">
              {errMsg && (
                <Alert variant="destructive" className="mb-3">
                  <AlertDescription className="font-mono text-xs">{errMsg}</AlertDescription>
                </Alert>
              )}
              <TabsContent value="result">
                {output ? (
                  <ToolResult result={result ?? output} />
                ) : !errMsg && (
                  <div className="empty">
                    <Terminal />
                    {unpublished
                      ? msg("该端点尚未发布上线，发布后即可在此拉取工具并在线调试。")
                      : loading || listMut.isPending ? msg("正在获取工具…") : invokeMut.isPending ? msg("正在执行…") : selectedTool ? msg("填写参数后调用 ") + selectedTool : msg("请选择已发布的端点并拉取工具")}
                  </div>
                )}
              </TabsContent>
              <TabsContent value="response">
                <pre className="response">{output ? JSON.stringify(output, null, 2) : msg("等待响应…")}</pre>
              </TabsContent>
              <TabsContent value="app">
                {uiHtml && (
                  <iframe
                    title={msg("MCP App Playground 预览")}
                    sandbox="allow-scripts"
                    ref={preview}
                    srcDoc={uiHtml}
                    className="h-[420px] w-full rounded-md border bg-white"
                    onLoad={(e) => {
                      sendLanguage();
                      const res = (output as { result?: unknown })?.result;
                      if (res) {
                        e.currentTarget.contentWindow?.postMessage(
                          { jsonrpc: "2.0", method: "ui/notifications/tool-result", params: res },
                          "*"
                        );
                      }
                    }}
                  />
                )}
              </TabsContent>
            </CardContent>
          </Tabs>
        </Card>
      </div>
    </div>
  );
}
