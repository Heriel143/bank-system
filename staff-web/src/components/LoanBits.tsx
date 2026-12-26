import type { InstalmentLine, LoanApplication, LoanPosting, ScheduledInstalment } from '../api/types'
import { formatDate, formatDateTime, label } from '../lib/format'
import { AFFORDABILITY_PERCENT, affordabilityPercent, classInfo } from '../lib/loans'
import { DataTable } from './DataTable'
import { WithTip } from './kit'
import { Money } from './Money'
import { Pill, StatusTag, type Tone } from './StatusTag'

// The classes' colours, as Sand tones: current is good, then waiting, then bad.
const classTone: Record<string, Tone> = { green: 'good', gold: 'wait', orange: 'wait', volcano: 'bad', red: 'bad' }

/** ClassTag is a loan's classification, with the days behind it on hover. */
export function ClassTag({ value }: { value?: string }) {
  if (!value) return null
  const c = classInfo(value)
  return (
    <WithTip tip={c.days}>
      <Pill tone={classTone[c.color] ?? 'neutral'}>{c.label}</Pill>
    </WithTip>
  )
}

/** AffordabilityTag flags instalments that take more than the share of income the bank allows. */
export function AffordabilityTag({ app }: { app: LoanApplication }) {
  const pct = affordabilityPercent(app)
  const share = pct === null ? '' : ` (${pct}% of income)`
  return app.affordable ? (
    <Pill tone="good">Affordable{share}</Pill>
  ) : (
    <WithTip tip={`With this loan, instalments take more than ${AFFORDABILITY_PERCENT}% of the customer's monthly income.`}>
      <Pill tone="wait">
        Over {AFFORDABILITY_PERCENT}% of income{share}
      </Pill>
    </WithTip>
  )
}

/** QuoteSchedule is a quote's instalments, before the loan exists. */
export function QuoteSchedule({ schedule, currency }: { schedule: ScheduledInstalment[]; currency: string }) {
  return (
    <DataTable<ScheduledInstalment>
      rowKey="number"
      rows={schedule}
      pageSize={12}
      columns={[
        { title: '#', dataIndex: 'number', width: 48 },
        { title: 'Due', render: (l) => formatDate(l.due_date) },
        { title: 'Principal', align: 'right', render: (l) => <Money amount={l.principal} currency={currency} /> },
        { title: 'Interest', align: 'right', render: (l) => <Money amount={l.interest} currency={currency} /> },
        { title: 'Payment', align: 'right', render: (l) => <Money amount={l.payment} currency={currency} /> },
        { title: 'Balance after', align: 'right', render: (l) => <Money amount={l.balance} currency={currency} /> },
      ]}
    />
  )
}

/** InstalmentTable is a loan's schedule as it stands: what's paid, due and overdue, penalties included. */
export function InstalmentTable({ schedule, currency }: { schedule: InstalmentLine[]; currency: string }) {
  return (
    <DataTable<InstalmentLine>
      rowKey="number"
      rows={schedule}
      rowClassName={(l) => (l.status === 'overdue' ? 'bg-bad/50' : undefined)}
      columns={[
        { title: '#', dataIndex: 'number', width: 48 },
        { title: 'Due', render: (l) => formatDate(l.due_date) },
        { title: 'Principal', align: 'right', render: (l) => <Money amount={l.principal} currency={currency} /> },
        { title: 'Interest', align: 'right', render: (l) => <Money amount={l.interest} currency={currency} /> },
        {
          title: 'Penalty',
          align: 'right',
          render: (l) => (l.penalty ? <Money amount={l.penalty} currency={currency} /> : <span className="text-muted-foreground">—</span>),
        },
        { title: 'Payment', align: 'right', render: (l) => <Money amount={l.payment} currency={currency} /> },
        {
          title: 'Paid',
          align: 'right',
          render: (l) => <Money amount={l.paid_principal + l.paid_interest + l.paid_penalty} currency={currency} />,
        },
        { title: 'Still owed', align: 'right', render: (l) => <Money amount={l.owed} currency={currency} /> },
        { title: 'Status', render: (l) => <StatusTag value={l.status} /> },
      ]}
    />
  )
}

/** PostingsTable is what has moved on a loan's account: disbursement, interest, penalties, repayments. */
export function PostingsTable({ postings, currency }: { postings: LoanPosting[]; currency: string }) {
  return (
    <DataTable<LoanPosting>
      rowKey="id"
      rows={postings}
      pageSize={15}
      empty="Nothing posted yet"
      columns={[
        { title: 'When', render: (p) => formatDateTime(p.posted_at ?? p.created_at) },
        { title: 'What', render: (p) => label(p.kind) },
        { title: 'Instalment', render: (p) => (p.instalment ? `#${p.instalment}` : '—') },
        { title: 'How', render: (p) => (p.source ? label(p.source) : '—') },
        { title: 'Amount', align: 'right', render: (p) => <Money amount={p.amount} currency={currency} /> },
        {
          title: 'Status',
          wrap: true,
          render: (p) => (
            <>
              <StatusTag value={p.status} />
              {p.failure_reason && <span className="ml-2 text-destructive">{p.failure_reason}</span>}
            </>
          ),
        },
      ]}
    />
  )
}
