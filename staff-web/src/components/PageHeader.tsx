import type { ReactNode } from 'react'

/** PageHeader is a page's title, a line under it, and its actions. */
export function PageHeader({ title, subtitle, extra }: { title: ReactNode; subtitle?: ReactNode; extra?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div className="min-w-0">
        <h1 className="m-0 text-[30px] leading-tight font-semibold tracking-[-0.02em] md:text-[34px]">{title}</h1>
        {subtitle && <p className="mt-1 mb-0 text-muted-foreground">{subtitle}</p>}
      </div>
      {extra && <div className="flex flex-wrap items-center gap-2">{extra}</div>}
    </div>
  )
}
