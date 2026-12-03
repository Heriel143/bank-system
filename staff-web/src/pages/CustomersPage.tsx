import { useInfiniteQuery } from '@tanstack/react-query'
import { Alert, Button, Card, Flex, Input, Select, Table } from 'antd'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { Customer } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { errorMessage } from '../lib/errors'
import { formatDate, fullName, label } from '../lib/format'
import { useBranches } from '../lib/hooks'

const statuses = ['pending_kyc', 'kyc_submitted', 'active', 'rejected', 'suspended', 'closed']

export function CustomersPage() {
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const status = params.get('status') ?? ''
  const { branchName } = useBranches()

  const query = useInfiniteQuery({
    queryKey: ['customers', { q, status }],
    queryFn: ({ pageParam }) => api.customers({ q, status, cursor: pageParam, limit: 50 }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
  })
  const rows = query.data?.pages.flatMap((p) => p.customers) ?? []

  const update = (next: Record<string, string>) => {
    const p = new URLSearchParams(params)
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v)
      else p.delete(k)
    }
    setParams(p, { replace: true })
  }

  return (
    <>
      <PageHeader title="Customers" subtitle="Search by customer number, phone, NIDA number or name" />
      <Card>
        <Flex gap={12} wrap style={{ marginBottom: 16 }}>
          <Input.Search
            allowClear
            placeholder="CUS-…, 0754 123 456, NIDA, or a name"
            defaultValue={q}
            onSearch={(v) => update({ q: v.trim() })}
            style={{ maxWidth: 420 }}
            enterButton
          />
          <Select
            allowClear
            placeholder="Any status"
            value={status || undefined}
            onChange={(v) => update({ status: v ?? '' })}
            options={statuses.map((s) => ({ value: s, label: label(s) }))}
            style={{ width: 200 }}
          />
        </Flex>
        {query.error && <Alert type="error" showIcon title={errorMessage(query.error)} style={{ marginBottom: 16 }} />}
        <Table<Customer>
          rowKey="id"
          loading={query.isLoading}
          dataSource={rows}
          pagination={false}
          columns={[
            { title: 'Name', render: (_, c) => <Link to={`/customers/${c.id}`}>{fullName(c)}</Link> },
            { title: 'Number', dataIndex: 'customer_number' },
            { title: 'Phone', dataIndex: 'phone' },
            { title: 'Branch', render: (_, c) => branchName(c.home_branch_id) },
            { title: 'Status', render: (_, c) => <StatusTag value={c.status} /> },
            { title: 'Joined', render: (_, c) => formatDate(c.created_at) },
          ]}
        />
        {query.hasNextPage && (
          <Flex justify="center" style={{ marginTop: 16 }}>
            <Button onClick={() => void query.fetchNextPage()} loading={query.isFetchingNextPage}>Load more</Button>
          </Flex>
        )}
      </Card>
    </>
  )
}
