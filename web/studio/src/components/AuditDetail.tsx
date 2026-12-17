import { msg, locale } from "@/lib/i18n";
import { Sheet, SheetContent, SheetTitle, SheetHeader, SheetDescription } from "@/components/ui/sheet";
import type { AuditLogItem } from "@toolbox-studio/shared";

export function AuditDetail({ detail, close }: { detail?: AuditLogItem; close: () => void }) {
  let formattedDetail = "";
  if (detail?.detailJson) {
    try {
      const parsed = JSON.parse(detail.detailJson);
      if (parsed && Object.keys(parsed).length > 0) formattedDetail = JSON.stringify(parsed, null, 2);
    } catch {
      formattedDetail = detail.detailJson;
    }
  }
  return <Sheet open={!!detail} onOpenChange={open => { if (!open) close(); }}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader><SheetTitle>{msg("审计详情")}</SheetTitle><SheetDescription>{detail && new Date(detail.createdAt).toLocaleString(locale)}</SheetDescription></SheetHeader>
        {detail && <div className="space-y-4 px-4 pb-6">
          <dl className="text-sm">{Object.entries({ [msg("动作")]: detail.action, [msg("状态")]: detail.status, [msg("耗时")]: detail.durationMs + " ms", [msg("端点")]: detail.endpointSlug, [msg("目标对象")]: detail.targetId, [msg("调用方")]: detail.actor, [msg("记录编号")]: detail.id }).map(([label, value]) =>
            <div className="grid grid-cols-[5rem_1fr] border-t py-3" key={label}><dt className="text-muted-foreground">{label}</dt><dd className="break-all font-mono text-xs">{value || "—"}</dd></div>)}</dl>
          {formattedDetail && <div className="space-y-1.5 border-t pt-3">
            <div className="text-xs font-medium text-muted-foreground">Trace / Detail</div>
            <pre className="max-h-72 overflow-auto rounded-lg border bg-muted/50 p-3 font-mono text-xs">{formattedDetail}</pre>
          </div>}
        </div>}
      </SheetContent>
    </Sheet>;
}
