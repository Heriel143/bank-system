import { Link } from 'react-router'
import { Button } from '../components/ui/button'

function StatusPage({ code, title, text, action }: { code: string; title: string; text?: string; action: string }) {
  return (
    <div className="grid place-items-center py-20 text-center">
      <div className="brand-tile mb-5 grid size-16 place-items-center rounded-[20px] text-2xl font-bold text-primary">{code}</div>
      <h1 className="m-0 text-[28px] font-semibold tracking-[-0.02em]">{title}</h1>
      {text && <p className="m-0 mt-2 text-muted-foreground">{text}</p>}
      <Button asChild className="mt-6">
        <Link to="/">{action}</Link>
      </Button>
    </div>
  )
}

/** Forbidden is a page shown to a role it isn't for. */
export function Forbidden() {
  return <StatusPage code="403" title="Not for your role" text="This page is for other members of staff." action="Back to Today" />
}

export function NotFound() {
  return <StatusPage code="404" title="Page not found" action="Back to Today" />
}
