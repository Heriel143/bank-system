import { useQuery } from '@tanstack/react-query'
import { api } from '../api'
import type { Till } from '../api/types'
import { formatDateTime } from '../lib/format'
import { useStaffNames } from '../lib/hooks'
import { DataTable, type Column } from './DataTable'
import { ErrorAlert, Panel } from './kit'
import { Money } from './Money'

/**
 * ClosedTills lists the last 30 days' closed tills with their counts: a
 * teller's own, or (showTeller) a branch's, for a manager.
 */
export function ClosedTills({ showTeller = false }: { showTeller?: boolean }) {
  const { staffName } = useStaffNames()
  const { data, isLoading, error } = useQuery({ queryKey: ['tills', 'closed'], queryFn: api.closedTills })
  const columns: Column<Till>[] = [
    { title: 'Closed', render: (t) => formatDateTime(t.closed_at) },
    ...(showTeller ? [{ title: 'Teller', render: (t: Till) => staffName(t.teller_staff_id) }] : []),
    { title: 'Currency', dataIndex: 'currency' },
    { title: 'Expected', align: 'right', render: (t) => <Money amount={t.expected_amount} currency={t.currency} /> },
    { title: 'Counted', align: 'right', render: (t) => <Money amount={t.counted_amount} currency={t.currency} /> },
    { title: 'Variance', align: 'right', render: (t) => <Money amount={t.variance} currency={t.currency} signed /> },
  ]
  return (
    <Panel title="Closed tills, last 30 days">
      <ErrorAlert error={error} />
      <DataTable<Till> rowKey="id" loading={isLoading} rows={data ?? []} pageSize={10} empty="No tills closed yet" columns={columns} />
    </Panel>
  )
}
