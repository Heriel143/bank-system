import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { CaseStatus, SupportCase } from '../api/types'
import { DataTable } from '../components/DataTable'
import { ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { CaseStatusTag, CustomerRef } from '../components/SupportBits'
import { Button } from '../components/ui/button'
import { formatDateTime } from '../lib/format'
import { caseStatuses } from '../lib/support'
import { cn } from '../lib/utils'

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
        extra={
          <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching}>
            Refresh
          </LoadingButton>
        }
      />
      <div className="mb-4 flex flex-wrap gap-2" role="group" aria-label="Filter by status">
        {chips.map((c) => (
          <button
            key={c.value || 'all'}
            type="button"
            aria-pressed={status === c.value}
            onClick={() => setParams(c.value ? { status: c.value } : {})}
            className={cn(
              'rounded-full px-4 py-1.5 text-[13px] font-semibold transition-colors',
              status === c.value ? 'bg-primary text-primary-foreground' : 'bg-card text-foreground hover:bg-muted',
            )}
          >
            {c.label}
          </button>
        ))}
      </div>
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<SupportCase>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          pageSize={20}
          empty={status === 'open' || status === '' ? 'Nobody is waiting for a person.' : 'No cases here.'}
          columns={[
            {
              title: 'Subject',
              wrap: true,
              render: (c) => (
                <Link className="font-semibold" to={`/support/${c.id}`}>
                  {c.subject || <span className="font-normal text-muted-foreground italic">No subject</span>}
                </Link>
              ),
            },
            { title: 'Customer', render: (c) => <CustomerRef id={c.customer_id} /> },
            { title: 'Status', render: (c) => <CaseStatusTag status={c.status} /> },
            { title: 'Opened', render: (c) => formatDateTime(c.opened_at) },
            { title: 'Last activity', render: (c) => formatDateTime(c.updated_at) },
            {
              title: '',
              align: 'right',
              render: (c) => (
                <Button asChild size="sm" variant={c.status === 'open' ? 'default' : 'outline'}>
                  <Link to={`/support/${c.id}`}>{c.status === 'closed' ? 'View' : 'Answer'}</Link>
                </Button>
              ),
            },
          ]}
        />
      </Panel>
    </>
  )
}
