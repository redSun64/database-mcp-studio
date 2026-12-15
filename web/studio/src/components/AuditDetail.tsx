import { msg, locale } from "@/lib/i18n";
import { Sheet, SheetContent, SheetTitle, SheetHeader, SheetDescription } from "@/components/ui/sheet";
import type { AuditLogItem } from "@toolbox-studio/shared";

export function AuditDetail({ detail, close }: { detail?: AuditLogItem; close: () => void }) {
  return <Sheet open={!!detail} onOpenChange={open => { if (!open) close(); }}>
      <SheetContent className="overflow-y-auto">
        <SheetHeader><SheetTitle>{msg("审计详情")}</SheetTitle><SheetDescription>{detail && new Date(detail.createdAt).toLocaleString(locale)}</SheetDescription></SheetHeader>
        {detail && <dl className="px-4 text-sm">{Object.entries({ [msg("动作")]: detail.action, [msg("状态")]: detail.status, [msg("耗时")]: detail.durationMs + " ms", [msg("端点")]: detail.endpointSlug, [msg("目标对象")]: detail.targetId, [msg("调用方")]: detail.actor, [msg("记录编号")]: detail.id }).map(([label, value]) =>
          <div className="grid grid-cols-[5rem_1fr] border-t py-3" key={label}><dt className="text-muted-foreground">{label}</dt><dd className="break-all">{value || "—"}</dd></div>)}</dl>}
      </SheetContent>
    </Sheet>;
}
