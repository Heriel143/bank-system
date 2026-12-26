import type { ReactNode } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { brand } from '../theme'

/** AuthShell frames the sign-in and password pages: sand, the tile, a card. */
export function AuthShell({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="grid min-h-screen place-items-center bg-background p-4">
      <div className="w-full max-w-[400px]">
        <div className="mb-6 flex flex-col items-center gap-3 text-center">
          <span className="brand-tile grid size-14 place-items-center rounded-lg text-2xl font-bold text-[#181512]" aria-hidden="true">
            {brand.name.charAt(0)}
          </span>
          <div>
            <p className="m-0 text-2xl font-semibold tracking-[-0.01em]">{brand.name}</p>
            <p className="m-0 text-muted-foreground">{brand.portalName}</p>
          </div>
        </div>
        <Card className="rounded-lg border-0 shadow-none">
          <CardHeader>
            <CardTitle className="text-xl">{title}</CardTitle>
          </CardHeader>
          <CardContent>{children}</CardContent>
        </Card>
      </div>
    </div>
  )
}
