# Database MCP Studio Typography

Studio and the embedded MCP App Renderer share one typography system, defined as design tokens in `web/studio/src/index.css` and consumed through Tailwind utilities or the `--type-*` aliases.

## Font families

| Role | Stack | Notes |
| --- | --- | --- |
| Sans / UI (`--font-sans`) | `Inter Variable` → `MiSans VF` → `PingFang SC` → `HarmonyOS Sans SC` → `Microsoft YaHei` | Latin letters and digits use Inter; Chinese falls back to MiSans automatically. No manual language-specific `font-family` switches. |
| Heading (`--font-heading`) | `var(--font-sans)` | Headings use the same stack, weights 600 only. |
| Mono / code (`--font-mono`) | `JetBrains Mono Variable` → `JetBrains Mono` → `MiSans VF` → `MiSans` → system monospace | Code blocks, SQL/JSON editors, inline `<code>`, tokens and raw technical output only. Human-readable card/list metadata such as tool names, source names and connection hosts use the sans stack so the whole UI stays on MiSans/Inter. |

## Type scale

Every text utility (`text-3xs` … `text-3xl`) bundles its own line-height so pages do not invent ad-hoc `text-[11px]` / `leading-*` combinations.

| Token | Size | Line height | Typical usage |
| --- | --- | --- | --- |
| `text-3xs` | 11px | 16px | Dense badges, table micro-labels |
| `text-2xs` | 12px | 18px | Metadata, badges, helper captions |
| `text-xs` | 13px | 20px | Compact labels, table cells, filters |
| `text-sm` | 14px | 22px | Default UI controls, lists, secondary body |
| `text-base` | 15px | 24px | Body copy, forms, primary content |
| `text-lg` | 16px | 24px | Section titles, card headings |
| `text-xl` | 18px | 26px | Page sub-titles, metric values |
| `text-2xl` | 22px | 30px | Page titles |
| `text-3xl` | 28px | 36px | Display values |

Semantic CSS aliases for non-Tailwind rules:

```css
--type-body-size: var(--text-base);
--type-body-leading: var(--text-base--line-height);
--type-caption-size: var(--text-xs);
--type-caption-leading: var(--text-xs--line-height);
--type-label-weight: var(--font-weight-medium);
--type-heading-weight: var(--font-weight-semibold);
```

## Weights

| Token | Value | Usage |
| --- | --- | --- |
| `font-normal` | 400 | Body, descriptions, table values |
| `font-medium` | 500 | Labels, active navigation, button/action text |
| `font-semibold` | 600 | Headings, card titles, key metrics |
| `font-bold` | 700 | Rare emphasis only; avoid for dense UI |

Do not introduce intermediate weights such as 550 or 650; both Inter and MiSans are variable fonts, but the design system only uses the four steps above.

## CJK / Latin mixing rules

1. Font stack order handles mixed text automatically: Inter draws Latin/digits, MiSans draws CJK. Do not stack `MiSans` before Inter.
2. Do not insert manual spaces between Chinese and English words or numbers; `text-autospace: normal` plus `text-spacing-trim: trim-start` provide progressive mixing and punctuation trimming where supported.
3. Use `tabular-nums` for tables, metrics, counters, timestamps and version numbers.
4. Keep Chinese punctuation full-width in Chinese copy and half-width in English copy; keep actual code snippets, SQL and JSON in `font-mono`, while UI display names and metadata use the sans stack.
5. Code blocks and inline code use `--font-mono`; Chinese comments inside them remain readable through the MiSans fallback.
6. Do not force `-webkit-font-smoothing: antialiased` on Windows; keep `auto` so ClearType subpixel hinting stays sharp at 11–14px.

## Adding UI

- Prefer `text-xs` / `text-sm` / `text-base` and `font-normal` / `font-medium` / `font-semibold` over arbitrary pixel classes.
- If a new size is genuinely required, add it to the `@theme` block in `index.css` instead of hardcoding `text-[Npx]`.
- Monaco and custom editor surfaces use `EDITOR_FONT`, which mirrors the `--font-mono` stack.
