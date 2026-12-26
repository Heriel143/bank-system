import { useQuery } from '@tanstack/react-query'
import { Alert, Button, Card, Flex, Table, Tag, Typography } from 'antd'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { CaseStatus, SupportCase } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { CaseStatusTag, CustomerRef } from '../components/SupportBits'
import { errorMessage } from '../lib/errors'
import { formatDateTime } from '../lib/format'
import { caseStatuses } from '../lib/support'

const chips: { value: CaseStatus | ''; label: string }[] = [{ value: '', label: 'All' }, ...caseStatuses]

/** The support queue: chats customers handed to a person from BOT, waiting ones first. */
export function SupportQueuePage() {
  const [params, setParams] = useSearchParams()
  const raw = params.get('status') ?? ''
  const status = (chips.some((c) => c.value === raw) ? raw : '') as CaseStatus | ''
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['support-cases', status],
    queryFn: () => api.supportCases(status),
    refetchInterval: 30_000,
  })

  return (
    <>
      <PageHeader
        title="Support"
        subtitle="Customers who tapped Person in BOT's chat. Waiting ones come first, oldest first; your reply reaches their chat."
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      <Flex gap={8} wrap style={{ marginBottom: 16 }} role="group" aria-label="Filter by status">
        {chips.map((c) => (
          <Tag.CheckableTag
            key={c.value || 'all'}
            checked={status === c.value}
            onChange={() => setParams(c.value ? { status: c.value } : {})}
            style={{ padding: '4px 12px', fontSize: 14 }}
          >
            {c.label}
          </Tag.CheckableTag>
        ))}
      </Flex>
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<SupportCase>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={{ pageSize: 20, hideOnSinglePage: true }}
          locale={{ emptyText: status === 'open' || status === '' ? 'Nobody is waiting for a person.' : 'No cases here.' }}
          columns={[
            {
              title: 'Subject',
              render: (_, c) => (
                <Link to={`/support/${c.id}`}>
                  {c.subject || <Typography.Text type="secondary" italic>No subject</Typography.Text>}
                </Link>
              ),
            },
            { title: 'Customer', render: (_, c) => <CustomerRef id={c.customer_id} /> },
            { title: 'Status', render: (_, c) => <CaseStatusTag status={c.status} /> },
            { title: 'Opened', render: (_, c) => formatDateTime(c.opened_at) },
            { title: 'Last activity', render: (_, c) => formatDateTime(c.updated_at) },
            {
              title: '',
              align: 'right',
              render: (_, c) => (
                <Link to={`/support/${c.id}`}>
                  <Button type={c.status === 'open' ? 'primary' : 'default'} size="small">
                    {c.status === 'closed' ? 'View' : 'Answer'}
                  </Button>
                </Link>
              ),
            },
          ]}
        />
      </Card>
    </>
  )
}
