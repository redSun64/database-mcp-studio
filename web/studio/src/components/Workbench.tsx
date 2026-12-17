import { msg } from "@/lib/i18n";
import { useEffect, useRef, useState, type CSSProperties, type ComponentProps, type ReactNode } from "react";
import Monaco, { loader } from "@monaco-editor/react";

import { Textarea } from "@/components/ui/textarea";
import { Button } from "@/components/ui/button";

loader.config({ paths: { vs: new URL("/vs", window.location.origin).href } });

export const EDITOR_FONT = "'JetBrains Mono Variable', 'JetBrains Mono', 'MiSans VF', 'Cascadia Code', Consolas, monospace";

export const EDITOR_THEME = { light: "studio-light", dark: "studio-dark" };

// Atom One-inspired palettes: purple keywords, green strings, amber numbers.
// Avoid the harsh pure-red strings of the stock Monaco light theme.
let themes: Promise<void> | undefined;
function ensureThemes() {
  themes ??= loader.init().then((monaco) => {
    monaco.editor.defineTheme(EDITOR_THEME.light, {
      base: "vs",
      inherit: true,
      rules: [
        { token: "comment", foreground: "7c8799", fontStyle: "italic" },
        { token: "keyword", foreground: "8b3dbb" },
        { token: "string", foreground: "2f8f5b" },
        { token: "string.sql", foreground: "2f8f5b" },
        { token: "number", foreground: "b35c00" },
        { token: "number.sql", foreground: "b35c00" },
        { token: "type", foreground: "2563b8" },
        { token: "identifier", foreground: "2b3245" },
        { token: "delimiter", foreground: "5c6a80" },
        { token: "operator", foreground: "5c6a80" },
        { token: "operator.sql", foreground: "5c6a80" },
        { token: "predefined", foreground: "2563b8" },
        { token: "function", foreground: "2563b8" },
      ],
      colors: {
        "editor.background": "#ffffff",
        "editor.foreground": "#2b3245",
        "editorLineNumber.foreground": "#9aa5b5",
        "editorLineNumber.activeForeground": "#4c5a70",
        "editor.lineHighlightBackground": "#f4f7fb",
        "editor.selectionBackground": "#dbe6ff",
        "editor.inactiveSelectionBackground": "#eaf0ff",
        "editorIndentGuide.background1": "#e7ecf3",
        "editorIndentGuide.activeBackground1": "#c7d2e2",
      },
    });
    monaco.editor.defineTheme(EDITOR_THEME.dark, {
      base: "vs-dark",
      inherit: true,
      rules: [
        { token: "comment", foreground: "6f8199", fontStyle: "italic" },
        { token: "keyword", foreground: "c792ea" },
        { token: "string", foreground: "8fd694" },
        { token: "string.sql", foreground: "8fd694" },
        { token: "number", foreground: "f0a868" },
        { token: "number.sql", foreground: "f0a868" },
        { token: "type", foreground: "82aaff" },
        { token: "identifier", foreground: "d7e0ea" },
        { token: "delimiter", foreground: "93a4bb" },
        { token: "operator", foreground: "93a4bb" },
        { token: "operator.sql", foreground: "93a4bb" },
        { token: "predefined", foreground: "82aaff" },
        { token: "function", foreground: "7fd1ff" },
      ],
      colors: {
        "editor.background": "#0f1723",
        "editor.foreground": "#d7e0ea",
        "editorLineNumber.foreground": "#526277",
        "editorLineNumber.activeForeground": "#b4c2d4",
        "editor.lineHighlightBackground": "#162131",
        "editor.selectionBackground": "#29406b",
        "editor.inactiveSelectionBackground": "#1d2c44",
        "editorIndentGuide.background1": "#1d2a3b",
        "editorIndentGuide.activeBackground1": "#34465e",
      },
    });
  });
  return themes;
}

// Keep the document editable while Monaco starts or if an asset is unavailable.
export function Editor(
  props: Omit<ComponentProps<typeof Monaco>, "onChange"> & { onChange: (value: string | undefined) => void },
) {
  const [plain, setPlain] = useState(false);
  const [ready, setReady] = useState(false);
  useEffect(() => {
    let active = true;
    ensureThemes()
      .then(() => {
        if (active) setReady(true);
      })
      .catch(() => {
        if (active) setPlain(true);
      });
    return () => {
      active = false;
    };
  }, []);
  const fallback = (
    <Textarea
      className="block size-full resize-none bg-card p-4 font-mono text-sm leading-6 outline-offset-[-2px]"
      aria-label={props.defaultLanguage + msg(" 文本编辑器")}
      spellCheck={false}
      value={props.value ?? ""}
      onFocus={() => setPlain(true)}
      onChange={(e) => props.onChange(e.target.value)}
    />
  );
  return plain || !ready ? (
    fallback
  ) : (
    <Monaco {...props} options={{ wordWrap: "on", padding: { top: 10 }, fontFamily: EDITOR_FONT, fontLigatures: true, ...props.options }} loading={fallback} />
  );
}

export function Splitter({
  label,
  value,
  min,
  max,
  change,
  axis = "left",
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  change: (n: number) => void;
  axis?: "left" | "right" | "bottom";
}) {
  const vertical = axis !== "bottom";
  const drag = useRef<{ origin: number; value: number; length: number } | undefined>(undefined);
  const move = (delta: number) => change(Math.max(min, Math.min(max, Math.round(delta))));
  const direction = axis === "left" ? 1 : -1;
  return (
    <div
      className={"splitter " + axis}
      tabIndex={0}
      role="separator"
      aria-label={label}
      title={label + msg(" · 拖动或使用方向键")}
      aria-orientation={vertical ? "vertical" : "horizontal"}
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      onPointerDown={(e) => {
        const parent = e.currentTarget.parentElement!;
        drag.current = {
          origin: vertical ? e.clientX : e.clientY,
          value,
          length: vertical ? parent.clientWidth : parent.clientHeight,
        };
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        const start = drag.current;
        if (start && e.currentTarget.hasPointerCapture(e.pointerId))
          move(
            start.value + (direction * 100 * ((vertical ? e.clientX : e.clientY) - start.origin)) / start.length,
          );
      }}
      onLostPointerCapture={() => {
        drag.current = undefined;
      }}
      onKeyDown={(e) => {
        const step = (vertical ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"]).indexOf(e.key);
        if (step < 0) return;
        e.preventDefault();
        move(value + direction * (step ? 2 : -2));
      }}
    />
  );
}

export function Workbench({
  panels,
  children,
  activePanel: panel,
  onPanelChange: setPanel,
  leftCollapsed,
  rightCollapsed,
}: {
  activePanel: number;
  onPanelChange: (index: number) => void;
  leftCollapsed: boolean;
  rightCollapsed: boolean;
  panels: string[];
  children: ReactNode;
}) {
  const [left, setLeft] = useState(21);
  const [right, setRight] = useState(28);
  return (
    <>
      <div className="pane-switch" aria-label={msg("工作区布局")}>
        {panels.map((label, index) => (
          <Button
            key={label}
            size="sm"
            aria-pressed={index === panel}
            variant={index === panel ? "secondary" : "ghost"}
            onClick={() => setPanel(index)}
          >
            {label}
          </Button>
        ))}
      </div>
      <div
        className={
          "panes sql" + (leftCollapsed ? " left-collapsed" : "") + (rightCollapsed ? " right-collapsed" : "")
        }
        data-panel={panel}
        style={{ "--left": left + "%", "--right": right + "%" } as CSSProperties}
      >
        {children}
        {!leftCollapsed && <Splitter label={msg("左栏宽度")} value={left} min={18} max={30} change={setLeft} />}
        {!rightCollapsed && (
          <Splitter label={msg("右栏宽度")} axis="right" value={right} min={24} max={38} change={setRight} />
        )}
      </div>
    </>
  );
}
