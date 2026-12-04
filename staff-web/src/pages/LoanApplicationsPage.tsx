import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Card, Flex, Segmented, Table, Tag, Typography } from 'antd'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { ApplicationStatus, LoanApplication } from '../api/types'
import { useMe } from '../auth/context'
import { AffordabilityTag } from '../components/LoanBits'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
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
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      <Segmented<ApplicationStatus>
        style={{ marginBottom: 16 }}
        value={status}
        onChange={(v) => setParams({ status: v })}
        options={statuses}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<LoanApplication>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={{ pageSize: 20, hideOnSinglePage: true }}
          scroll={{ x: 1100 }}
          locale={{ emptyText: `No applications are ${label(status).toLowerCase()}.` }}
          columns={[
            {
              title: 'Application',
              render: (_, a) => <Link to={`/loans/applications/${a.id}`}>{a.number}</Link>,
            },
            {
              title: 'Customer',
              render: (_, a) => (
                <>
                  <div>{a.customer_name || '—'}</div>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    {a.customer_number}
                  </Typography.Text>
                </>
              ),
            },
            { title: 'Product', render: (_, a) => a.product.name },
            {
              title: 'Amount',
              align: 'right',
              render: (_, a) => (
                <Flex vertical align="flex-end">
                  <Money amount={a.amount} currency={a.product.currency} />
                  {aboveLimit(a) && <Tag color="purple" style={{ marginInlineEnd: 0 }}>Manager approves</Tag>}
                </Flex>
              ),
            },
            { title: 'Term', render: (_, a) => `${a.term_months} months` },
            { title: 'Instalment', align: 'right', render: (_, a) => <Money amount={a.instalment} currency={a.product.currency} /> },
            { title: 'Affordability', render: (_, a) => <AffordabilityTag app={a} /> },
            { title: 'Branch', render: (_, a) => branchName(a.branch_id) },
            { title: 'Channel', render: (_, a) => label(a.channel) },
            { title: 'Applied', render: (_, a) => formatDateTime(a.created_at) },
            { title: 'Status', render: (_, a) => <StatusTag value={a.status} /> },
          ]}
        />
      </Card>
    </>
  )
}
