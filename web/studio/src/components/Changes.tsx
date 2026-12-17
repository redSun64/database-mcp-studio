import { msg } from "@/lib/i18n";
import { Check, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { keyOf, meta, type Navigate, type Workspace } from "@/lib/workspace";

export function Changes({ space, go }: { space: Workspace; go?: Navigate }) {
  if (!space.diff)
    return (
      <p className="notice">{space.loading ? msg("正在读取草稿…") : msg("无法核对线上版本，请刷新后重试。")}</p>
    );
  if (!space.diff.changes.length)
    return (
      <p className="notice">
        <Check size={16} />
        {space.live ? msg("草稿与线上版本一致") : msg("还没有已保存的配置")}
      </p>
    );
  return (
    <div className="changes">
      {space.diff.changes.map((change) => {
        const item = space.config[change.kind].find((row) => keyOf(row) === change.name);
        return (
          <Button
            variant="surface"
            size="fit"
            key={change.kind + "/" + change.name}
            disabled={!item || !go}
            onClick={() => go?.(change.kind, item?.id)}
          >
            <small>{msg(change.action)}</small>
            <span>{meta[change.kind].name}</span>
            <code>{change.name}</code>
            {item && go && <ChevronRight size={14} />}
          </Button>
        );
      })}
    </div>
  );
}
