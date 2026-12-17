// Legacy declarative template apps have no stored HTML file. Seed a small,
// readable MCP App page from their template config so the HTML editor is useful.
export function legacyStarterHTML(name: string, configJson: string): string {
  let config: Record<string, unknown> = {};
  try {
    const parsed = JSON.parse(configJson || "{}");
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) config = parsed as Record<string, unknown>;
  } catch { /* keep empty config */ }
  const configText = JSON.stringify(config).replace(/</g, "\\u003c");
  const title = typeof config.title === "string" && config.title.trim() ? config.title : name || "MCP App";
  const titleText = JSON.stringify(title).replace(/</g, "\\u003c");
  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${title.replace(/[<>&"]/g, "")}</title>
<style>
  :root { color-scheme: light; font-family: Inter, "PingFang SC", "Microsoft YaHei", system-ui, sans-serif; color: #202435; background: #fff; }
  body { margin: 0; padding: 16px; }
  h1 { margin: 0; font-size: 18px; }
  h2 { margin: 0 0 10px; font-size: 14px; }
  .subtitle { margin: 4px 0 14px; color: #64748b; font-size: 12px; }
  .grid { display: grid; gap: 12px; }
  .card { border: 1px solid #e1e5ed; border-radius: 10px; padding: 12px; background: #fff; }
  .metrics { display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); gap: 10px; }
  .metric-label { color: #64748b; font-size: 12px; }
  .metric-value { margin-top: 4px; font-size: 22px; font-weight: 600; font-variant-numeric: tabular-nums; }
  table { width: 100%; border-collapse: collapse; font-size: 12px; }
  th, td { padding: 6px 8px; border-bottom: 1px solid #eef1f6; text-align: left; }
  th { color: #64748b; font-weight: 500; }
  .bar-row { display: grid; grid-template-columns: minmax(80px, 160px) 1fr auto; align-items: center; gap: 8px; margin: 6px 0; font-size: 12px; }
  .bar-track { height: 10px; border-radius: 999px; background: #eef2ff; overflow: hidden; }
  .bar-fill { height: 100%; border-radius: 999px; background: #4254d2; }
  .empty { padding: 36px 12px; text-align: center; color: #64748b; font-size: 13px; }
</style>
</head>
<body>
<div id="app"></div>
<script>
(function () {
  var CONFIG = ${configText};
  var COLORS = ['#4254d2', '#0ea5a4', '#f59e0b', '#a855f7', '#ef4444'];
  var root = document.getElementById('app');

  function esc(value) {
    return String(value == null ? '—' : value).replace(/[&<>"]/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c];
    });
  }
  function parsePayload(params) {
    if (!params || typeof params !== 'object') return params;
    if (params.structuredContent !== undefined) return params.structuredContent;
    if (Array.isArray(params.content)) {
      var parsed = params.content.map(function (item) {
        if (!item || item.type !== 'text' || typeof item.text !== 'string') return item;
        try { return JSON.parse(item.text); } catch (_) { return { text: item.text }; }
      });
      return parsed.length === 1 ? parsed[0] : parsed;
    }
    return params;
  }
  function extractRows(data, path) {
    var cur = data;
    if (path) {
      var parts = path.split('.');
      for (var i = 0; i < parts.length; i++) { var part = parts[i]; if (cur && typeof cur === 'object' && part in cur) cur = cur[part]; else { cur = undefined; break; } }
    } else if (cur && typeof cur === 'object' && !Array.isArray(cur) && Array.isArray(cur.rows)) {
      cur = cur.rows;
    }
    if (Array.isArray(cur)) return cur.map(function (row) { return row && typeof row === 'object' && !Array.isArray(row) ? row : { value: row }; });
    if (cur && typeof cur === 'object') return [cur];
    if (cur !== undefined && cur !== null) return [{ value: cur }];
    return [];
  }
  function series(spec) {
    return spec.yFields && spec.yFields.length ? spec.yFields : spec.yField ? [spec.yField] : [];
  }
  function chartHTML(spec, rows) {
    var xKey = spec.xField || '';
    var keys = series(spec);
    if (!xKey || !keys.length) return '<div class="empty">缺少图表字段配置</div>';
    var sample = rows.slice(0, 20);
    var max = 0;
    sample.forEach(function (row) { keys.forEach(function (key) { max = Math.max(max, Number(row[key]) || 0); }); });
    if (!max) max = 1;
    var html = '';
    sample.forEach(function (row) {
      keys.forEach(function (key) {
        var value = Number(row[key]) || 0;
        var pct = Math.max(2, Math.round(value / max * 100));
        html += '<div class="bar-row"><span>' + esc(row[xKey]) + '</span><span class="bar-track"><span class="bar-fill" style="display:block;width:' + pct + '%;background:' + COLORS[keys.indexOf(key) % COLORS.length] + '"></span></span><span>' + esc(value) + '</span></div>';
      });
    });
    return html;
  }
  function tableHTML(spec, rows) {
    if (!rows.length) return '<div class="empty">暂无数据</div>';
    var columns = spec.columns && spec.columns.length ? spec.columns : [];
    if (!columns.length) {
      var seen = {};
      rows.slice(0, 20).forEach(function (row) { Object.keys(row).forEach(function (key) { seen[key] = true; }); });
      columns = Object.keys(seen);
    }
    var head = '<tr>' + columns.map(function (col) { return '<th>' + esc(col) + '</th>'; }).join('') + '</tr>';
    var body = rows.map(function (row) {
      return '<tr>' + columns.map(function (col) { return '<td>' + esc(row[col]) + '</td>'; }).join('') + '</tr>';
    }).join('');
    return '<table><thead>' + head + '</thead><tbody>' + body + '</tbody></table>';
  }
  function metricsHTML(spec, rows) {
    var first = rows[0] || {};
    var metrics = spec.metrics && spec.metrics.length ? spec.metrics : Object.keys(first).slice(0, 4).map(function (key) { return { label: key, field: key }; });
    return '<div class="metrics">' + metrics.map(function (metric) {
      return '<div><div class="metric-label">' + esc(metric.label || metric.field) + '</div><div class="metric-value">' + esc((metric.prefix || '') + (first[metric.field] == null ? '—' : first[metric.field]) + (metric.suffix || '')) + '</div></div>';
    }).join('') + '</div>';
  }
  function render(data) {
    var title = esc(CONFIG.title || ${titleText});
    var subtitle = CONFIG.subtitle ? '<p class="subtitle">' + esc(CONFIG.subtitle) + '</p>' : '';
    var html = '<h1>' + title + '</h1>' + subtitle;
    if (data == null) {
      html += '<div class="card"><div class="empty">等待 MCP 工具返回数据…</div></div>';
      root.innerHTML = html;
      return;
    }
    var components = Array.isArray(CONFIG.components) && CONFIG.components.length ? CONFIG.components : [{ id: 'table', type: 'table' }];
    html += '<div class="grid">';
    components.forEach(function (spec) {
      var rows = extractRows(data, spec.dataPath || CONFIG.dataPath);
      var body = spec.type === 'table' ? tableHTML(spec, rows)
        : spec.type === 'metric_cards' ? metricsHTML(spec, rows)
        : chartHTML(spec, rows);
      html += '<section class="card">' + (spec.title ? '<h2>' + esc(spec.title) + '</h2>' : '') + body + '</section>';
    });
    html += '</div>';
    root.innerHTML = html;
  }
  window.addEventListener('message', function (event) {
    var message = event.data;
    if (!message || typeof message !== 'object') return;
    if (message.method === 'studio/language') {
      document.documentElement.lang = message.locale === 'zh-CN' ? 'zh-CN' : 'en';
    }
    if (message.method === 'ui/notifications/tool-result' && message.params) {
      render(parsePayload(message.params));
    }
  });
  try {
    window.parent.postMessage({ jsonrpc: '2.0', id: 1, method: 'ui/initialize', params: { appInfo: { name: 'mcp-app', version: '1.0.0' }, appCapabilities: {} } }, '*');
  } catch (_) {}
  render(null);
})();
</script>
</body>
</html>`;
}
