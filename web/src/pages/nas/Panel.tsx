import type { ReactNode } from 'react'

export function Panel({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section className="min-w-0 px-6 py-4">
      <div className="mb-3 flex items-baseline justify-between gap-3 text-[11px] text-mute">
        <h4 className="truncate font-medium tracking-wide">{title}</h4>
        {aside}
      </div>
      {children}
    </section>
  )
}
