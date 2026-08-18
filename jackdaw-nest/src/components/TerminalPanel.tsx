import type { ReactNode } from 'react'
import { useId } from 'react'

// A bordered "BBS window" panel. The ASCII corner/rule glyphs are
// decorative only (aria-hidden); the panel's real accessible name comes
// from a normal heading, so a screen reader announces "Workflow, region"
// rather than a wall of box-drawing characters (Constitution Art. IX).
export function TerminalPanel({ title, children, actions }: { title: string; children: ReactNode; actions?: ReactNode }) {
  const headingId = useId()
  return (
    <section className="panel" aria-labelledby={headingId}>
      <div className="panel__titlebar">
        <span aria-hidden="true" className="panel__rule">
          ┌─[
        </span>
        <h2 id={headingId} className="panel__title">
          {title}
        </h2>
        <span aria-hidden="true" className="panel__rule panel__rule--grow">
          ]─────────────────
        </span>
        {actions}
      </div>
      <div className="panel__body">{children}</div>
    </section>
  )
}
