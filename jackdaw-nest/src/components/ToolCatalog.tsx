import type { ToolDefinition } from '../types'

export function ToolCatalog({ tools }: { tools: ToolDefinition[] }) {
  if (tools.length === 0) {
    return <p className="muted">No tools registered on the connected jackdaw agent.</p>
  }
  return (
    <ul className="tool-catalog">
      {tools.map((t) => (
        <li key={t.Name}>
          <code>{t.Name}</code>
          <span className="muted"> — {t.Description}</span>
        </li>
      ))}
    </ul>
  )
}
