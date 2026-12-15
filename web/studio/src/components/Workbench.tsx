import { msg } from "@/lib/i18n";
import { useEffect, useRef, useState, type CSSProperties, type ComponentProps, type ReactNode } from "react";
import Monaco, { loader } from "@monaco-editor/react";
import { Columns3, Maximize2 } from "lucide-react";
import { Textarea } from "@/components/ui/textarea";
import { Button } from "@/components/ui/button";

loader.config({ paths: { vs: new URL("/vs", window.location.origin).href } });

// Keep the document editable while Monaco starts or if an asset is unavailable.
export function Editor(props: Omit<ComponentProps<typeof Monaco>, "onChange"> & { onChange: (value: string | undefined) => void }) {
  const [plain, setPlain] = useState(false);
  const [ready, setReady] = useState(false);
  useEffect(() => {
    let active = true;
    loader.init().then(() => { if (active) setReady(true); }).catch(() => {
      if (active) setPlain(true);
    });
    return () => { active = false; };
  }, []);
  const fallback = (
    <Textarea
      className="block size-full resize-none bg-card p-4 font-mono text-sm leading-6 outline-offset-[-2px]"
      aria-label={props.defaultLanguage + msg(" 文本编辑器")}
      spellCheck={false}
      value={props.value ?? ""}
      onFocus={() => setPlain(true)}
      onChange={e => props.onChange(e.target.value)}
    />
  );
  return plain || !ready ? fallback : <Monaco {...props} options={{ wordWrap: "on", padding: { top: 10 }, ...props.options }} loading={fallback} />;
}

export function Splitter({ label, value, min, max, change, axis = "left" }: {
  label: string; value: number; min: number; max: number; change: (n: number) => void; axis?: "left" | "right" | "bottom";
}) {
  const vertical = axis !== "bottom";
  const drag = useRef<{ origin: number; value: number; length: number } | undefined>(undefined);
  const move = (delta: number) => change(Math.max(min, Math.min(max, Math.round(delta))));
  const direction = axis === "left" ? 1 : -1;
  return <div className={"splitter " + axis} tabIndex={0} role="separator" aria-label={label} title={label + msg(" · 拖动或使用方向键")}
    aria-orientation={vertical ? "vertical" : "horizontal"} aria-valuenow={value} aria-valuemin={min} aria-valuemax={max}
    onPointerDown={e => {
      const parent = e.currentTarget.parentElement!;
      drag.current = { origin: vertical ? e.clientX : e.clientY, value, length: vertical ? parent.clientWidth : parent.clientHeight };
      e.currentTarget.setPointerCapture(e.pointerId);
    }}
    onPointerMove={e => {
      const start = drag.current;
      if (start && e.currentTarget.hasPointerCapture(e.pointerId)) move(start.value + direction * 100 * ((vertical ? e.clientX : e.clientY) - start.origin) / start.length);
    }}
    onLostPointerCapture={() => { drag.current = undefined; }}
    onKeyDown={e => {
      const step = (vertical ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"]).indexOf(e.key);
      if (step < 0) return;
      e.preventDefault();
      move(value + direction * (step ? 2 : -2));
    }} />;
}

export function Workbench({ panels, children, kind, activePanel, onPanelChange }: {
  activePanel?: number; onPanelChange?: (index: number) => void;
  panels: string[]; children: ReactNode; kind: "sql" | "app";
}) {
  const [left, setLeft] = useState(22);
  const [right, setRight] = useState(kind === "app" ? 33 : 26);
  const [localPanel, setLocalPanel] = useState(1);
  const panel = activePanel ?? localPanel;
  const setPanel = onPanelChange ?? setLocalPanel;
  const [focus, setFocus] = useState(false);
  return (
    <>
      <div className="pane-switch" aria-label={msg("工作区布局")}>
        {panels.map((label, index) => (
          <Button key={label} size="sm" aria-pressed={index === panel}
            variant={index === panel ? "secondary" : "ghost"}
            onClick={() => setPanel(index)}>{label}</Button>
        ))}
        <Button variant="outline" size="sm" aria-pressed={focus} onClick={() => setFocus(!focus)}>
          {focus ? <Columns3 /> : <Maximize2 />}{focus ? msg("恢复三栏") : msg("专注编辑")}
        </Button>
      </div>
      <div className={"panes " + kind} data-panel={panel} data-focus={focus}
        style={{ "--left": left + "%", "--right": right + "%" } as CSSProperties}>
        {children}
        <Splitter label={msg("左栏宽度")} value={left} min={19} max={30} change={setLeft} />
        <Splitter label={msg("右栏宽度")} axis="right" value={right} min={23} max={37} change={setRight} />
      </div>
    </>
  );
}
