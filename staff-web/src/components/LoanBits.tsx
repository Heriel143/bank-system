import { Table, Tag, Tooltip, Typography } from 'antd'
import type { InstalmentLine, LoanApplication, LoanPosting, ScheduledInstalment } from '../api/types'
import { formatDate, formatDateTime, label } from '../lib/format'
import { AFFORDABILITY_PERCENT, affordabilityPercent, classInfo } from '../lib/loans'
import { Money } from './Money'
import { StatusTag } from './StatusTag'

/** ClassTag is a loan's classification, with the days behind it on hover. */
export function ClassTag({ value }: { value?: string }) {
  if (!value) return null
  const c = classInfo(value)
  return (
    <Tooltip title={c.days}>
      <Tag color={c.color}>{c.label}</Tag>
    </Tooltip>
  )
}

/** AffordabilityTag flags instalments that take more than the share of income the bank allows. */
export function AffordabilityTag({ app }: { app: LoanApplication }) {
  const pct = affordabilityPercent(app)
  const share = pct === null ? '' : ` (${pct}% of income)`
  return app.affordable ? (
    <Tag color="green">Affordable{share}</Tag>
  ) : (
    <Tooltip title={`With this loan, instalments take more than ${AFFORDABILITY_PERCENT}% of the customer's monthly income.`}>
      <Tag color="orange">Over {AFFORDABILITY_PERCENT}% of income{share}</Tag>
    </Tooltip>
  )
}

/** QuoteSchedule is a quote's instalments, before the loan exists. */
export function QuoteSchedule({ schedule, currency }: { schedule: ScheduledInstalment[]; currency: string }) {
  return (
    <Table<ScheduledInstalment>
      rowKey="number"
      size="small"
      dataSource={schedule}
      pagination={schedule.length > 12 ? { pageSize: 12, hideOnSinglePage: true } : false}
      columns={[
        { title: '#', dataIndex: 'number', width: 48 },
        { title: 'Due', render: (_, l) => formatDate(l.due_date) },
        { title: 'Principal', align: 'right', render: (_, l) => <Money amount={l.principal} currency={currency} /> },
        { title: 'Interest', align: 'right', render: (_, l) => <Money amount={l.interest} currency={currency} /> },
        { title: 'Payment', align: 'right', render: (_, l) => <Money amount={l.payment} currency={currency} /> },
        { title: 'Balance after', align: 'right', render: (_, l) => <Money amount={l.balance} currency={currency} /> },
      ]}
    />
  )
}

/** InstalmentTable is a loan's schedule as it stands: what's paid, due and overdue, penalties included. */
export function InstalmentTable({ schedule, currency }: { schedule: InstalmentLine[]; currency: string }) {
  return (
    <Table<InstalmentLine>
      rowKey="number"
      size="small"
      dataSource={schedule}
      pagination={false}
      scroll={{ x: 900 }}
      onRow={(l) => (l.status === 'overdue' ? { style: { background: '#fff1f0' } } : {})}
      columns={[
        { title: '#', dataIndex: 'number', width: 48 },
        { title: 'Due', render: (_, l) => formatDate(l.due_date) },
        { title: 'Principal', align: 'right', render: (_, l) => <Money amount={l.principal} currency={currency} /> },
        { title: 'Interest', align: 'right', render: (_, l) => <Money amount={l.interest} currency={currency} /> },
        {
          title: 'Penalty',
          align: 'right',
          render: (_, l) => (l.penalty ? <Money amount={l.penalty} currency={currency} /> : <Typography.Text type="secondary">—</Typography.Text>),
        },
        { title: 'Payment', align: 'right', render: (_, l) => <Money amount={l.payment} currency={currency} /> },
        {
          title: 'Paid',
          align: 'right',
          render: (_, l) => <Money amount={l.paid_principal + l.paid_interest + l.paid_penalty} currency={currency} />,
        },
        { title: 'Still owed', align: 'right', render: (_, l) => <Money amount={l.owed} currency={currency} /> },
        { title: 'Status', render: (_, l) => <StatusTag value={l.status} /> },
      ]}
    />
  )
}

/** PostingsTable is what has moved on a loan's account: disbursement, interest, penalties, repayments. */
export function PostingsTable({ postings, currency }: { postings: LoanPosting[]; currency: string }) {
  return (
    <Table<LoanPosting>
      rowKey="id"
      size="small"
      dataSource={postings}
      pagination={{ pageSize: 15, hideOnSinglePage: true }}
      locale={{ emptyText: 'Nothing posted yet' }}
      columns={[
        { title: 'When', render: (_, p) => formatDateTime(p.posted_at ?? p.created_at) },
        { title: 'What', render: (_, p) => label(p.kind) },
        { title: 'Instalment', render: (_, p) => (p.instalment ? `#${p.instalment}` : '—') },
        { title: 'How', render: (_, p) => (p.source ? label(p.source) : '—') },
        { title: 'Amount', align: 'right', render: (_, p) => <Money amount={p.amount} currency={currency} /> },
        {
          title: 'Status',
          render: (_, p) => (
            <>
              <StatusTag value={p.status} />
              {p.failure_reason && <Typography.Text type="danger">{p.failure_reason}</Typography.Text>}
            </>
          ),
        },
      ]}
    />
  )
}
