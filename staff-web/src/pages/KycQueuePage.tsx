import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api'
import type { Customer } from '../api/types'
import { DataTable } from '../components/DataTable'
import { ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { Button } from '../components/ui/button'
import { formatDateTime, fullName } from '../lib/format'
import { useBranches } from '../lib/hooks'

export function KycQueuePage() {
  const { branchName } = useBranches()
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['customers', { status: 'kyc_submitted' }],
    queryFn: () => api.customers({ status: 'kyc_submitted', limit: 100 }),
  })

  return (
    <>
      <PageHeader
        title="KYC queue"
        subtitle="Customers who sent their details and documents, oldest first"
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<Customer>
          rowKey="id"
          loading={isLoading}
          rows={data?.customers ?? []}
          empty="Nobody is waiting for review."
          columns={[
            { title: 'Customer', render: (c) => <Link className="font-semibold" to={`/kyc/${c.id}`}>{fullName(c)}</Link> },
            { title: 'Number', dataIndex: 'customer_number' },
            { title: 'Phone', dataIndex: 'phone' },
            { title: 'Branch', render: (c) => branchName(c.home_branch_id) },
            { title: 'Submitted', render: (c) => formatDateTime(c.kyc_submitted_at) },
            {
              title: '',
              align: 'right',
              render: (c) => (
                <Button asChild size="sm">
                  <Link to={`/kyc/${c.id}`}>Review</Link>
                </Button>
              ),
            },
          ]}
        />
      </Panel>
    </>
  )
}
