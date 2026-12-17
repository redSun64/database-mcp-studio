import { msg } from "@/lib/i18n";
import { useState } from "react";
import type { TypeDescriptor } from "@toolbox-studio/shared";
import { Boxes, BrainCircuit, Database, Flame, Globe, Network, Server, Waves, Waypoints, Zap, type LucideIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Filter } from "@/components/Filter";
import { sourceIcons } from "@/lib/source-icons";

const groups = {
  "关系型": ["sqlite", "mysql", "postgres", "mssql", "oracle", "firebird", "cockroachdb", "tidb", "oceanbase", "yugabytedb", "singlestore"],
  "分析": ["clickhouse", "snowflake", "trino", "mindsdb"],
  "文档与搜索": ["mongodb", "elasticsearch", "couchbase"],
  "键值与宽列": ["redis", "valkey", "cassandra", "scylladb"],
  "图数据库": ["neo4j", "dgraph", "arcadedb", "falkordb"],
  "接口": ["http"],
};

const marks: Record<string, [LucideIcon, string]> = {
  arcadedb:[Network,"#d36117"], falkordb:[Waypoints,"#844de0"], firebird:[Flame,"#db510b"],
  http:[Globe,"#1776ce"], mindsdb:[BrainCircuit,"#8e52cf"], mssql:[Server,"#cc3434"],
  oceanbase:[Waves,"#006bc6"], tidb:[Boxes,"#ce223e"], valkey:[Zap,"#12816e"], yugabytedb:[Database,"#f16b2f"],
};
export function SourceIcon({ type }: { type: string }) {
  const [Icon, color] = marks[type] ?? [Database, "currentColor"];
  const logo = sourceIcons[type];
  return <span className="driver-mark" aria-hidden="true" style={{color:logo?.[0] ?? color}}>
    {logo ? <svg viewBox="0 0 24 24" fill="currentColor"><path d={logo[1]} /></svg> : <Icon />}
  </span>;
}

export function SourcePicker({ sources, selected, choose }: {
  sources: TypeDescriptor[]; selected: string; choose: (next: string) => void;
}) {
  const [query, setQuery] = useState("");
  const [group, setGroup] = useState("");
  const rows = sources.filter(s => (group === "" || groups[group as keyof typeof groups].includes(s.type)) &&
    (s.label + " " + s.type).toLowerCase().includes(query.trim().toLowerCase()));
  return <section className="drivers sheet-list">
    <header><h2>{msg("选择数据源")}</h2><span>{rows.length} / {sources.length}</span></header>
    <Filter label={msg("搜索数据源名称或类型")} value={query} change={setQuery} empty={false} />
    <div className="driver-groups">{["", ...Object.keys(groups)].map(key =>
      <Button variant="surface" size="fit" key={key} aria-pressed={group === key} onClick={() => setGroup(key)}>{key ? msg(key as keyof typeof groups) : msg("全部")}</Button>)}</div>
    <div className="driver-list">{rows.map(s => <Button variant="surface" size="fit" key={s.type} aria-pressed={s.type === selected} onClick={() => choose(s.type)}>
      <SourceIcon type={s.type}/>{s.label}
    </Button>)}</div>
    {!rows.length && <div className="empty">{msg("没有匹配的数据源")}<Button variant="surface" size="fit" onClick={() => { setQuery(""); setGroup(""); }}>{msg("清空筛选")}</Button></div>}
  </section>;
}
