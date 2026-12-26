import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { ApplicationStatus, LoanApplication } from '../api/types'
import { useMe } from '../auth/context'
import { DataTable } from '../components/DataTable'
import { ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { AffordabilityTag } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { Segments } from '../components/Segments'
import { Pill, StatusTag } from '../components/StatusTag'
import { formatDateTime, label } from '../lib/format'
import { aboveLimit } from '../lib/loans'
import { useBranches } from '../lib/hooks'

const statuses: { value: ApplicationStatus; label: string }[] = [
  { value: 'submitted', label: 'To recommend' },
  { value: 'recommended', label: 'To approve' },
  { value: 'approved', label: 'To disburse' },
  { value: 'disbursed', label: 'Disbursed' },
  { value: 'declined', label: 'Declined' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'cancelled', label: 'Cancelled' },
]

/** The queue of loan applications, by where they are in review. */
export function LoanApplicationsPage() {
  const me = useMe()
  const { branchName } = useBranches()
  const [params, setParams] = useSearchParams()
  // Each role starts where its work is: officers recommend, managers approve.
  const start: ApplicationStatus = me.roles.includes('loan_officer') ? 'submitted' : 'recommended'
  const status = (params.get('status') as ApplicationStatus | null) ?? start
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['loan-applications', status],
    queryFn: () => api.loanApplications(status),
    refetchInterval: 30_000,
  })

  return (
    <>
      <PageHeader
        title="Loan applications"
        subtitle="A loan officer recommends; another officer or a branch manager approves (above the product's limit, a manager only); then it's disbursed."
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <div className="mb-4">
        <Segments<ApplicationStatus> label="Where in review" value={status} onChange={(v) => setParams({ status: v })} options={statuses} />
      </div>
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<LoanApplication>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          pageSize={20}
          empty={`No applications are ${label(status).toLowerCase()}.`}
          columns={[
            {
              title: 'Application',
              render: (a) => <Link className="font-semibold" to={`/loans/applications/${a.id}`}>{a.number}</Link>,
            },
            {
              title: 'Customer',
              render: (a) => (
                <>
                  <div>{a.customer_name || '—'}</div>
                  <div className="text-xs text-muted-foreground">{a.customer_number}</div>
                </>
              ),
            },
            { title: 'Product', render: (a) => a.product.name },
            {
              title: 'Amount',
              align: 'right',
              render: (a) => (
                <div className="flex flex-col items-end gap-1">
                  <Money amount={a.amount} currency={a.product.currency} />
                  {aboveLimit(a) && <Pill tone="info">Manager approves</Pill>}
                </div>
              ),
            },
            { title: 'Term', render: (a) => `${a.term_months} months` },
            { title: 'Instalment', align: 'right', render: (a) => <Money amount={a.instalment} currency={a.product.currency} /> },
            { title: 'Affordability', render: (a) => <AffordabilityTag app={a} /> },
            { title: 'Branch', render: (a) => branchName(a.branch_id) },
            { title: 'Channel', render: (a) => label(a.channel) },
            { title: 'Applied', render: (a) => formatDateTime(a.created_at) },
            { title: 'Status', render: (a) => <StatusTag value={a.status} /> },
          ]}
        />
      </Panel>
    </>
  )
}
