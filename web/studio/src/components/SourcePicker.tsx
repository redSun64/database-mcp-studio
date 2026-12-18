import { msg } from "@/lib/i18n";
import { useEffect, useMemo, useRef, useState } from "react";
import type { CatalogCategory, CatalogCapability, CatalogProduct } from "@toolbox-studio/shared";
import {
  Boxes, BrainCircuit, Check, Database, Flame, Globe, Grid2X2, List, Network, Search, Server, Waves, Waypoints, Zap, type LucideIcon,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { sourceIcons, sourceImages } from "@/lib/source-icons";

const marks: Record<string, [LucideIcon, string]> = {
  arcadedb: [Network, "#d36117"], falkordb: [Waypoints, "#844de0"], firebird: [Flame, "#db510b"],
  http: [Globe, "#1776ce"], mindsdb: [BrainCircuit, "#8e52cf"], mssql: [Server, "#cc3434"],
  oceanbase: [Waves, "#006bc6"], tidb: [Boxes, "#ce223e"], valkey: [Zap, "#12816e"], yugabytedb: [Database, "#f16b2f"],
  mariadb: [Database, "#006a8e"], starrocks: [Database, "#5b6bd6"], doris: [Database, "#2f80ed"],
  dameng: [Database, "#7a5cff"], kingbase: [Database, "#e06c00"], db2: [Database, "#054da7"],
};

export const capabilityLabel: Record<CatalogCapability, string> = {
  probe: "连接测试",
  schema: "结构浏览",
  query: "参数化查询",
  execute: "自由 SQL",
  operate: "非 SQL 操作",
};

export function capabilityLabelText(cap: CatalogCapability | string) {
  return capabilityLabel[cap as CatalogCapability] ? msg(capabilityLabel[cap as CatalogCapability] as never) : cap;
}

export function SourceIcon({ type }: { type: string }) {
  const [failed, setFailed] = useState("");
  const [Icon, color] = marks[type] ?? [Database, "currentColor"];
  const logo = sourceIcons[type];
  const image = sourceImages[type];
  if (image && failed !== image) {
    return <span className={`driver-mark driver-mark-dbx driver-mark-${type}`} aria-hidden="true"><img src={image} alt="" onError={() => setFailed(image)} /></span>;
  }
  return <span className="driver-mark" aria-hidden="true" style={{ color: logo?.[0] ?? color }}>
    {logo ? <svg viewBox="0 0 24 24" fill="currentColor"><path d={logo[1]} /></svg> : Icon === Database ? <strong>{type.slice(0, 2).toUpperCase()}</strong> : <Icon />}
  </span>;
}

const UNINSTALLED_MESSAGE = "当前版本未包含该驱动，请等待后续版本提供。";

export function SourcePicker({
  products, categories, selected, onSelect, onNext,
}: {
  products: CatalogProduct[];
  categories: CatalogCategory[];
  selected: string;
  onSelect: (id: string) => void;
  onNext: () => void;
}) {
  const selectable = useMemo(() => products.filter((p) => p.selectable && !p.legacy), [products]);
  const visibleCategories = useMemo(
    () => categories.filter((c) => c.id !== "all" && c.count > 0),
    [categories],
  );
  const allCategory = categories.find((c) => c.id === "all") ?? { id: "all", label: "全部", count: selectable.length };
  const [category, setCategory] = useState(() =>
    visibleCategories.some((c) => c.id === "common") ? "common" : visibleCategories[0]?.id ?? "all",
  );
  const [query, setQuery] = useState("");
  const [view, setView] = useState<"grid" | "list">("grid");
  const [notice, setNotice] = useState("");
  const gridRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!notice) return;
    const timer = window.setTimeout(() => setNotice(""), 6000);
    return () => window.clearTimeout(timer);
  }, [notice]);

  const normalizedQuery = query.trim().toLowerCase();
  const rows = useMemo(() => {
    if (normalizedQuery) {
      return selectable.filter((p) =>
        [p.label, p.id, p.sourceType ?? "", ...(p.aliases ?? [])]
          .join(" ")
          .toLowerCase()
          .includes(normalizedQuery),
      );
    }
    if (category === "all") return selectable;
    return selectable.filter((p) => p.categories.includes(category));
  }, [selectable, category, normalizedQuery]);

  const selectedProduct = selectable.find((p) => p.id === selected);
  const selectedVisible = !!selectedProduct && rows.some((p) => p.id === selected);
  const canNext = !!selectedProduct && selectedVisible && selectedProduct.installed && selectedProduct.available;

  function choose(product: CatalogProduct) {
    if (!product.installed) {
      setNotice(msg(UNINSTALLED_MESSAGE));
      onSelect("");
      return;
    }
    if (!product.available) {
      setNotice(product.unavailableReason || msg("当前运行环境缺少该驱动的必需依赖。"));
      onSelect("");
      return;
    }
    setNotice("");
    onSelect(product.id);
  }

  function selectCategory(id: string) {
    setCategory(id);
    setQuery("");
    setNotice("");
  }

  function handleGridKey(e: React.KeyboardEvent<HTMLDivElement>) {
    if (!["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key)) return;
    const cards = Array.from(gridRef.current?.querySelectorAll<HTMLButtonElement>(".conn-card") ?? []);
    if (!cards.length) return;
    e.preventDefault();
    const current = cards.indexOf(document.activeElement as HTMLButtonElement);
    const columns = view === "grid" ? getComputedStyle(e.currentTarget).gridTemplateColumns.split(" ").length : 1;
    const step = e.key === "ArrowDown" ? columns : e.key === "ArrowUp" ? -columns : e.key === "ArrowLeft" ? -1 : 1;
    const next = Math.max(0, Math.min(cards.length - 1, current + step));
    cards[next]?.focus();
  }

  const selectedLabel = selectedProduct?.label ?? selected;
  const displayCategories = [...visibleCategories, allCategory];

  return (
    <section className="conn-picker" aria-label={msg("数据库产品")}>
      <div className="conn-picker-tools">
        <div className="conn-view-toggle" role="group" aria-label={msg("视图切换")}>
          <Button variant={view === "grid" ? "secondary" : "ghost"} size="icon-sm" aria-label={msg("网格视图")} aria-pressed={view === "grid"} onClick={() => setView("grid")}><Grid2X2 /></Button>
          <Button variant={view === "list" ? "secondary" : "ghost"} size="icon-sm" aria-label={msg("列表视图")} aria-pressed={view === "list"} onClick={() => setView("list")}><List /></Button>
        </div>
        <div className="conn-search">
          <Search className="size-4 text-muted-foreground" aria-hidden="true" />
          <Input
            aria-label={msg("搜索数据库类型")}
            value={query}
            onChange={(e) => { setQuery(e.target.value); setNotice(""); }}
            placeholder={msg("搜索数据库类型（支持中文、英文和别名）")}
            autoFocus
          />
        </div>
      </div>
      <div className="conn-picker-body">
        <aside className="conn-cats" aria-label={msg("数据库分类")}>
          {displayCategories.map((cat) => (
            <button
              key={cat.id}
              type="button"
              className={"conn-cat" + (!normalizedQuery && category === cat.id ? " active" : "")}
              aria-pressed={!normalizedQuery && category === cat.id}
              onClick={() => selectCategory(cat.id)}
            >
              <span>{msg(cat.label as never)}</span>
              <small>{cat.count}</small>
            </button>
          ))}
        </aside>
        <div
          ref={gridRef}
          className={view === "grid" ? "conn-grid" : "conn-list"}
          role="listbox"
          aria-label={msg("数据库产品")}
          onKeyDown={handleGridKey}
        >
          {rows.map((product) => {
            const isSelected = product.id === selected && canNext;
            const unavailable = !product.installed || !product.available;
            const status = !product.installed ? msg("未安装") : !product.available ? msg("不可用") : "";
            return (
              <button
                key={product.id}
                type="button"
                role="option"
                aria-selected={isSelected}
                aria-label={status ? product.label + " · " + status : product.label}
                title={unavailable ? (!product.installed ? msg(UNINSTALLED_MESSAGE) : product.unavailableReason) : product.label}
                className={"conn-card" + (isSelected ? " selected" : "") + (unavailable ? " unavailable" : "")}
                onClick={() => choose(product)}
              >
                {isSelected && <span className="conn-check" aria-hidden="true"><Check /></span>}
                <span className="conn-card-icon"><SourceIcon type={product.id} /></span>
                <span className="conn-card-name">{msg(product.label as never)}</span>
                {status && <Badge variant={product.installed ? "outline" : "secondary"} className="conn-card-status">{status}</Badge>}
              </button>
            );
          })}
          {!rows.length && (
            <div className="conn-empty">
              <p>{msg("没有匹配的数据库类型")}</p>
              <Button variant="outline" size="sm" onClick={() => { setQuery(""); setNotice(""); }}>{msg("清空搜索")}</Button>
            </div>
          )}
        </div>
      </div>
      <footer className="conn-picker-foot">
        <div className="conn-foot-info">
          <span className="conn-foot-selected">
            {selectedLabel ? <>{msg("已选择")} <strong>{selectedLabel}</strong></> : msg("未选择")}
            {selectedProduct && !selectedVisible && <em className="ml-2 text-xs text-muted-foreground">{msg("当前筛选中不可见")}</em>}
          </span>
          {notice && <span className="conn-foot-notice" role="alert">{notice}</span>}
        </div>
        <Button size="sm" disabled={!canNext} onClick={onNext}>{msg("下一步")} →</Button>
      </footer>
    </section>
  );
}
