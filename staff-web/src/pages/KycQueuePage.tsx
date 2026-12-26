import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Card, Table } from 'antd'
import { Link } from 'react-router'
import { api } from '../api'
import type { Customer } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { errorMessage } from '../lib/errors'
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
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<Customer>
          rowKey="id"
          loading={isLoading}
          dataSource={data?.customers ?? []}
          pagination={false}
          locale={{ emptyText: 'Nobody is waiting for review.' }}
          columns={[
            { title: 'Customer', render: (_, c) => <Link to={`/kyc/${c.id}`}>{fullName(c)}</Link> },
            { title: 'Number', dataIndex: 'customer_number' },
            { title: 'Phone', dataIndex: 'phone' },
            { title: 'Branch', render: (_, c) => branchName(c.home_branch_id) },
            { title: 'Submitted', render: (_, c) => formatDateTime(c.kyc_submitted_at) },
            {
              title: '',
              align: 'right',
              render: (_, c) => (
                <Link to={`/kyc/${c.id}`}>
                  <Button type="primary" size="small">Review</Button>
                </Link>
              ),
            },
          ]}
        />
      </Card>
    </>
  )
}
