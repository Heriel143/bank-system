import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Card, Select, Space, Table, Tag, Typography } from 'antd'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { Loan } from '../api/types'
import { useMe } from '../auth/context'
import { ClassTag } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDate } from '../lib/format'
import { useBranches } from '../lib/hooks'
import { loanClasses } from '../lib/loans'

const loanStatuses = [
  { value: 'active', label: 'Active' },
  { value: 'disbursing', label: 'Disbursing' },
  { value: 'closed', label: 'Closed' },
  { value: 'written_off', label: 'Written off' },
  { value: 'failed', label: 'Failed' },
]

/** The loan book, filtered by status, class and (for head office) branch. Filters live in the address, to share. */
export function LoansPage() {
  const me = useMe()
  const branches = useBranches()
  const [params, setParams] = useSearchParams()
  const status = params.get('status') ?? 'active'
  const classification = params.get('classification') ?? ''
  const branch = params.get('branch') ?? ''
  const headOffice = me.branch_id === null
  const filter = { status: status === 'all' ? '' : status, classification, branch: headOffice ? branch : '' }
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['loans', filter],
    queryFn: () => api.loans(filter),
  })
  const set = (key: string, value?: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next)
  }

  return (
    <>
      <PageHeader
        title="Loans"
        subtitle={headOffice ? 'Every branch’s loans.' : `Loans at ${branches.branchName(me.branch_id)}.`}
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      <Space wrap style={{ marginBottom: 16 }}>
        <Select
          aria-label="Status"
          style={{ width: 160 }}
          value={status}
          onChange={(v) => set('status', v)}
          options={[{ value: 'all', label: 'Any status' }, ...loanStatuses]}
        />
        <Select
          aria-label="Classification"
          style={{ width: 220 }}
          value={classification}
          onChange={(v) => set('classification', v)}
          options={[{ value: '', label: 'Any class' }, ...loanClasses.map((c) => ({ value: c.value, label: `${c.label} (${c.days})` }))]}
        />
        {headOffice && (
          <Select
            aria-label="Branch"
            style={{ width: 200 }}
            value={branch}
            onChange={(v) => set('branch', v)}
            options={[{ value: '', label: 'Every branch' }, ...(branches.data ?? []).map((b) => ({ value: b.id, label: b.name }))]}
          />
        )}
      </Space>
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<Loan>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={{ pageSize: 25, hideOnSinglePage: true }}
          scroll={{ x: 1200 }}
          locale={{ emptyText: 'No loans match.' }}
          columns={[
            { title: 'Loan', render: (_, l) => <Link to={`/loans/${l.id}`}>{l.number}</Link> },
            {
              title: 'Customer',
              render: (_, l) => (
                <>
                  <Link to={`/customers/${l.customer_id}`}>{l.customer_name || 'Open'}</Link>
                  <br />
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>{l.customer_number}</Typography.Text>
                </>
              ),
            },
            { title: 'Product', render: (_, l) => l.product.name },
            ...(headOffice ? [{ title: 'Branch', render: (_: unknown, l: Loan) => branches.branchName(l.branch_id) }] : []),
            { title: 'Principal', align: 'right' as const, render: (_, l) => <Money amount={l.principal} currency={l.product.currency} /> },
            { title: 'Outstanding', align: 'right' as const, render: (_, l) => <Money amount={l.outstanding} currency={l.product.currency} /> },
            {
              title: 'Overdue',
              align: 'right' as const,
              render: (_, l) =>
                l.status === 'active' && l.overdue > 0 ? <Typography.Text type="danger"><Money amount={l.overdue} currency={l.product.currency} /></Typography.Text> : '—',
            },
            {
              title: 'Days behind',
              align: 'right' as const,
              render: (_, l) => (l.days_in_arrears > 0 ? <Typography.Text type="danger">{l.days_in_arrears}</Typography.Text> : 0),
            },
            { title: 'Class', render: (_, l) => <ClassTag value={l.classification} /> },
            {
              title: 'Status',
              render: (_, l) => (
                <>
                  <StatusTag value={l.status} />
                  {l.write_off_proposed_by && l.status === 'active' && <Tag color="magenta">Write-off proposed</Tag>}
                </>
              ),
            },
            { title: 'Disbursed', render: (_, l) => formatDate(l.disbursed_at) },
          ]}
        />
      </Card>
    </>
  )
}
