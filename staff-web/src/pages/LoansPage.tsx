import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { Loan } from '../api/types'
import { useMe } from '../auth/context'
import { DataTable, type Column } from '../components/DataTable'
import { FilterSelect } from '../components/FilterSelect'
import { ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { ClassTag } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { Pill, StatusTag } from '../components/StatusTag'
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

  const columns: Column<Loan>[] = [
    { title: 'Loan', render: (l) => <Link className="font-semibold" to={`/loans/${l.id}`}>{l.number}</Link> },
    {
      title: 'Customer',
      render: (l) => (
        <>
          <Link to={`/customers/${l.customer_id}`}>{l.customer_name || 'Open'}</Link>
          <div className="text-xs text-muted-foreground">{l.customer_number}</div>
        </>
      ),
    },
    { title: 'Product', render: (l) => l.product.name },
    ...(headOffice ? [{ title: 'Branch', render: (l: Loan) => branches.branchName(l.branch_id) }] : []),
    { title: 'Principal', align: 'right', render: (l) => <Money amount={l.principal} currency={l.product.currency} /> },
    { title: 'Outstanding', align: 'right', render: (l) => <Money amount={l.outstanding} currency={l.product.currency} /> },
    {
      title: 'Overdue',
      align: 'right',
      render: (l) =>
        l.status === 'active' && l.overdue > 0 ? (
          <span className="text-destructive">
            <Money amount={l.overdue} currency={l.product.currency} />
          </span>
        ) : (
          '—'
        ),
    },
    {
      title: 'Days behind',
      align: 'right',
      render: (l) => (l.days_in_arrears > 0 ? <span className="text-destructive">{l.days_in_arrears}</span> : 0),
    },
    { title: 'Class', render: (l) => <ClassTag value={l.classification} /> },
    {
      title: 'Status',
      render: (l) => (
        <span className="flex flex-wrap gap-1">
          <StatusTag value={l.status} />
          {l.write_off_proposed_by && l.status === 'active' && <Pill tone="bad">Write-off proposed</Pill>}
        </span>
      ),
    },
    { title: 'Disbursed', render: (l) => formatDate(l.disbursed_at) },
  ]

  return (
    <>
      <PageHeader
        title="Loans"
        subtitle={headOffice ? 'Every branch’s loans.' : `Loans at ${branches.branchName(me.branch_id)}.`}
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <div className="mb-4 flex flex-wrap gap-2">
        <FilterSelect
          label="Status"
          className="w-[160px] bg-card"
          value={status}
          onChange={(v) => set('status', v)}
          options={[{ value: 'all', label: 'Any status' }, ...loanStatuses]}
        />
        <FilterSelect
          label="Classification"
          className="w-[240px] bg-card"
          value={classification}
          onChange={(v) => set('classification', v)}
          options={[{ value: '', label: 'Any class' }, ...loanClasses.map((c) => ({ value: c.value, label: `${c.label} (${c.days})` }))]}
        />
        {headOffice && (
          <FilterSelect
            label="Branch"
            className="w-[200px] bg-card"
            value={branch}
            onChange={(v) => set('branch', v)}
            options={[{ value: '', label: 'Every branch' }, ...(branches.data ?? []).map((b) => ({ value: b.id, label: b.name }))]}
          />
        )}
      </div>
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<Loan> rowKey="id" loading={isLoading} rows={data ?? []} pageSize={25} empty="No loans match." columns={columns} />
      </Panel>
    </>
  )
}
