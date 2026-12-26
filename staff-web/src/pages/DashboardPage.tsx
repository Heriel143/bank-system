import { useQuery } from '@tanstack/react-query'
import { ArrowLeftRight, Banknote, FileCheck, MessagesSquare, ShieldCheck, type LucideIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { api } from '../api'
import type { Role } from '../api/types'
import { useMe } from '../auth/context'
import { can, type Permission } from '../auth/roles'
import { PageHeader } from '../components/PageHeader'
import { Pill, type Tone } from '../components/StatusTag'
import { Alert, AlertTitle } from '../components/ui/alert'
import { Button } from '../components/ui/button'
import { Card } from '../components/ui/card'
import { Skeleton } from '../components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '../components/ui/table'
import { ToggleGroup, ToggleGroupItem } from '../components/ui/toggle-group'
import { errorMessage } from '../lib/errors'
import { fullName, label } from '../lib/format'
import { useBranches } from '../lib/hooks'
import { formatMoney } from '../lib/money'
import { cn } from '../lib/utils'

type Kind = 'kyc' | 'cash' | 'transfer' | 'loan' | 'support'

/** One thing waiting on this person, from any of the queues. */
interface Item {
  id: string
  kind: Kind
  who: string
  what: string
  since: string
  status: string
  tone: Tone
  href: string
  action: string
}

const kinds: Record<Kind, { label: string; icon: LucideIcon }> = {
  support: { label: 'Support', icon: MessagesSquare },
  cash: { label: 'Cash', icon: Banknote },
  transfer: { label: 'Transfer', icon: ArrowLeftRight },
  kyc: { label: 'KYC', icon: ShieldCheck },
  loan: { label: 'Loan', icon: FileCheck },
}

/** waited is how long something has waited, the way a person says it. */
function waited(since: string, now: number): string {
  const min = Math.max(0, Math.round((now - new Date(since).getTime()) / 60_000))
  if (min < 60) return `${min} min`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h} h`
  return `${Math.floor(h / 24)} d ${h % 24} h`
}

/** useQueue gathers what waits on this person's roles, oldest first. */
function useQueue(roles: readonly Role[]) {
  const may = (p: Permission) => can(roles, p)
  // Loan officers recommend what's submitted; managers decide what's recommended.
  const loanStatus = may('loan.recommend') ? 'submitted' : may('loan.decide') ? 'recommended' : null
  const kyc = useQuery({
    queryKey: ['customers', { status: 'kyc_submitted' }],
    queryFn: () => api.customers({ status: 'kyc_submitted', limit: 100 }),
    enabled: may('documents.view'),
  })
  const cash = useQuery({ queryKey: ['approvals'], queryFn: api.approvals, enabled: may('cash.approve') })
  const transfers = useQuery({ queryKey: ['transfer-reviews'], queryFn: api.transferReviews, enabled: may('transfer.review') })
  const loans = useQuery({
    queryKey: ['loan-applications', loanStatus],
    queryFn: () => api.loanApplications(loanStatus!),
    enabled: loanStatus !== null,
  })
  const support = useQuery({
    queryKey: ['support-cases', 'open'],
    queryFn: () => api.supportCases('open'),
    enabled: may('support.answer'),
  })

  const items = useMemo(() => {
    const out: Item[] = []
    for (const c of kyc.data?.customers ?? []) {
      out.push({
        id: `kyc-${c.id}`, kind: 'kyc', who: fullName(c), what: `${c.customer_number} · documents sent`,
        since: c.kyc_submitted_at ?? c.updated_at, status: 'Waiting', tone: 'wait', href: `/kyc/${c.id}`, action: 'Review',
      })
    }
    for (const t of cash.data ?? []) {
      out.push({
        id: `cash-${t.id}`, kind: 'cash', who: t.account_number ? `Account ${t.account_number}` : 'Till',
        what: `${label(t.kind)} ${formatMoney(t.amount, t.currency)}`, since: t.created_at,
        status: 'Needs approval', tone: 'wait', href: '/approvals', action: 'Approve',
      })
    }
    for (const t of transfers.data ?? []) {
      out.push({
        id: `transfer-${t.id}`, kind: 'transfer', who: t.from_account_number ?? 'Transfer',
        what: `${formatMoney(t.amount, t.currency)} to ${t.to_name ?? t.to_account_number ?? 'another account'}`,
        since: t.created_at, status: 'Under review', tone: 'wait', href: '/transfers/reviews', action: 'Check',
      })
    }
    for (const a of loans.data ?? []) {
      out.push({
        id: `loan-${a.id}`, kind: 'loan', who: a.customer_name ?? a.number,
        what: `${a.product.name}, ${formatMoney(a.amount, a.product.currency)} over ${a.term_months} months`,
        since: a.recommended_at ?? a.created_at, status: label(a.status), tone: a.status === 'recommended' ? 'good' : 'info',
        href: `/loans/applications/${a.id}`, action: a.status === 'recommended' ? 'Decide' : 'Open',
      })
    }
    for (const s of support.data ?? []) {
      out.push({
        id: `support-${s.id}`, kind: 'support', who: s.subject || 'No subject', what: 'From BOT, the app',
        since: s.updated_at, status: 'Open', tone: 'info', href: `/support/${s.id}`, action: 'Reply',
      })
    }
    return out.sort((a, b) => a.since.localeCompare(b.since))
  }, [kyc.data, cash.data, transfers.data, loans.data, support.data])

  const all = [kyc, cash, transfers, loans, support]
  return {
    items,
    loading: all.some((q) => q.isLoading),
    error: all.find((q) => q.error)?.error,
  }
}

function Stat({ title, value, note, to, glow }: { title: string; value: number | string; note?: string; to?: string; glow?: boolean }) {
  const body = (
    <Card className={cn('h-full gap-0 rounded-lg border-0 p-5 shadow-none transition-colors', glow && 'glow', to && 'hover:bg-muted')}>
      <span className="text-[13px] font-medium text-muted-foreground">{title}</span>
      <b className="mt-1.5 block text-[38px] leading-tight font-light tracking-[-0.02em] tabular">{value}</b>
      {note && <span className="text-xs text-muted-foreground">{note}</span>}
    </Card>
  )
  return to ? (
    <Link to={to} className="block rounded-lg text-inherit no-underline focus-visible:ring-2 focus-visible:ring-ring">
      {body}
    </Link>
  ) : (
    body
  )
}

export function DashboardPage() {
  const me = useMe()
  const { branchName } = useBranches()
  const dashboard = useQuery({ queryKey: ['dashboard'], queryFn: api.dashboard, refetchInterval: 30_000 })
  const queue = useQueue(me.roles)
  const [filter, setFilter] = useState<Kind | 'all'>('all')
  // Captured once a render: "how long waited" needs a clock, and this page refetches.
  const [now] = useState(() => Date.now())
  const firstName = me.full_name.split(' ')[0]
  const today = new Date().toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' })

  const count = (k: Kind) => queue.items.filter((i) => i.kind === k).length
  const present = (Object.keys(kinds) as Kind[]).filter((k) => count(k) > 0)
  const shown = filter === 'all' ? queue.items : queue.items.filter((i) => i.kind === filter)
  const d = dashboard.data

  return (
    <>
      <PageHeader
        title={`Karibu, ${firstName}`}
        subtitle={`${me.branch_id ? `Today at ${branchName(me.branch_id)}` : 'Today across every branch'} · ${today}`}
      />
      {(dashboard.error || queue.error) && (
        <Alert variant="destructive" className="mb-5">
          <AlertTitle>{errorMessage(dashboard.error ?? queue.error)}</AlertTitle>
        </Alert>
      )}

      <section aria-label="Today" className="mb-5 grid grid-cols-[repeat(auto-fit,minmax(180px,1fr))] gap-4">
        <Stat glow title="Waiting on you" value={queue.loading ? '…' : queue.items.length} note={present.length ? `across ${present.length} queue${present.length > 1 ? 's' : ''}` : 'Nothing waiting'} />
        {can(me.roles, 'documents.view') && <Stat title="KYC to review" value={d?.kyc_waiting ?? '…'} to="/kyc" />}
        {can(me.roles, 'cash.approve') && <Stat title="Cash to approve" value={d?.approvals_waiting ?? '…'} to="/approvals" />}
        {can(me.roles, 'support.answer') && <Stat title="Support open" value={count('support')} to="/support" />}
        {can(me.roles, 'loan.applications') && <Stat title="Loan applications" value={count('loan')} note="waiting on you" to="/loans/applications" />}
        <Stat title="Active customers" value={d?.active_customers ?? '…'} to="/customers" />
        <Stat title="Open accounts" value={d?.open_accounts ?? '…'} />
        <Stat title="Open tills" value={d?.open_tills ?? '…'} to={can(me.roles, 'cash.handle') ? '/teller' : undefined} />
      </section>

      <Card className="gap-4 rounded-lg border-0 p-6 shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="m-0 text-lg font-semibold">Your queue</h2>
          {present.length > 1 && (
            <ToggleGroup
              type="single"
              value={filter}
              onValueChange={(v) => setFilter((v || 'all') as Kind | 'all')}
              aria-label="Show"
              className="flex-wrap gap-2"
            >
              <ToggleGroupItem value="all" className="rounded-full border px-3.5 data-[state=on]:bg-primary data-[state=on]:text-primary-foreground">
                All {queue.items.length}
              </ToggleGroupItem>
              {present.map((k) => (
                <ToggleGroupItem key={k} value={k} className="rounded-full border px-3.5 data-[state=on]:bg-primary data-[state=on]:text-primary-foreground">
                  {kinds[k].label} {count(k)}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
          )}
        </div>
        {queue.loading ? (
          <div className="space-y-3">
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
          </div>
        ) : shown.length === 0 ? (
          <p className="m-0 py-8 text-center text-muted-foreground">Nothing is waiting on you.</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead style={{ width: '16%' }}>What</TableHead>
                <TableHead style={{ width: '40%' }}>Who</TableHead>
                <TableHead style={{ width: '12%' }}>Waiting</TableHead>
                <TableHead style={{ width: '18%' }}>Status</TableHead>
                <TableHead style={{ width: '14%' }}>
                  <span className="sr-only">Action</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {shown.map((i) => {
                const Icon = kinds[i.kind].icon
                return (
                  <TableRow key={i.id}>
                    <TableCell>
                      <span className="inline-flex items-center gap-2.5 font-semibold">
                        <span className="grid size-9 place-items-center rounded-md bg-background" aria-hidden="true">
                          <Icon className="size-4" />
                        </span>
                        {kinds[i.kind].label}
                      </span>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <div className="font-semibold">{i.who}</div>
                      <div className="text-[13px] text-muted-foreground tabular">{i.what}</div>
                    </TableCell>
                    <TableCell className="tabular">{waited(i.since, now)}</TableCell>
                    <TableCell>
                      <Pill tone={i.tone}>{i.status}</Pill>
                    </TableCell>
                    <TableCell className="text-right">
                      <Button asChild size="sm">
                        <Link to={i.href}>{i.action}</Link>
                      </Button>
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        )}
      </Card>
    </>
  )
}
