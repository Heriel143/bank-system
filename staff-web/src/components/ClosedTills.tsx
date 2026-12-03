import { useQuery } from '@tanstack/react-query'
import { Alert, Card, Table } from 'antd'
import { api } from '../api'
import type { Till } from '../api/types'
import { errorMessage } from '../lib/errors'
import { formatDateTime } from '../lib/format'
import { useStaffNames } from '../lib/hooks'
import { Money } from './Money'

/**
 * ClosedTills lists the last 30 days' closed tills with their counts: a
 * teller's own, or (showTeller) a branch's, for a manager.
 */
export function ClosedTills({ showTeller = false }: { showTeller?: boolean }) {
  const { staffName } = useStaffNames()
  const { data, isLoading, error } = useQuery({ queryKey: ['tills', 'closed'], queryFn: api.closedTills })
  return (
    <Card title="Closed tills, last 30 days">
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Table<Till>
        rowKey="id"
        size="small"
        loading={isLoading}
        dataSource={data ?? []}
        pagination={{ pageSize: 10, hideOnSinglePage: true }}
        locale={{ emptyText: 'No tills closed yet' }}
        columns={[
          { title: 'Closed', render: (_, t) => formatDateTime(t.closed_at) },
          ...(showTeller ? [{ title: 'Teller', render: (_: unknown, t: Till) => staffName(t.teller_staff_id) }] : []),
          { title: 'Currency', dataIndex: 'currency' },
          { title: 'Expected', align: 'right', render: (_, t) => <Money amount={t.expected_amount} currency={t.currency} /> },
          { title: 'Counted', align: 'right', render: (_, t) => <Money amount={t.counted_amount} currency={t.currency} /> },
          { title: 'Variance', align: 'right', render: (_, t) => <Money amount={t.variance} currency={t.currency} signed /> },
        ]}
      />
    </Card>
  )
}
