import { useInfiniteQuery } from '@tanstack/react-query'
import { Search } from 'lucide-react'
import type { FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api'
import type { Customer } from '../api/types'
import { DataTable } from '../components/DataTable'
import { ErrorAlert, LoadingButton, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { formatDate, fullName, label } from '../lib/format'
import { useBranches } from '../lib/hooks'

const statuses = ['pending_kyc', 'kyc_submitted', 'active', 'rejected', 'suspended', 'closed']
const ANY = 'any'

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
  const search = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    update({ q: String(new FormData(e.currentTarget).get('q') ?? '').trim() })
  }

  return (
    <>
      <PageHeader title="Customers" subtitle="Search by customer number, phone, NIDA number or name" />
      <Panel>
        <div className="flex flex-wrap gap-3">
          <form role="search" onSubmit={search} className="flex w-full max-w-[460px] gap-2">
            <label className="sr-only" htmlFor="customer-search">Search customers</label>
            <Input id="customer-search" name="q" type="search" defaultValue={q} placeholder="CUS-…, 0754 123 456, NIDA, or a name" className="rounded-full" />
            <Button type="submit" aria-label="Search">
              <Search aria-hidden="true" />
            </Button>
          </form>
          <Select value={status || ANY} onValueChange={(v) => update({ status: v === ANY ? '' : v })}>
            <SelectTrigger className="w-[200px] rounded-full" aria-label="Status">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ANY}>Any status</SelectItem>
              {statuses.map((s) => (
                <SelectItem key={s} value={s}>{label(s)}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <ErrorAlert error={query.error} />
        <DataTable<Customer>
          rowKey="id"
          loading={query.isLoading}
          rows={rows}
          empty="No customers match."
          columns={[
            { title: 'Name', render: (c) => <Link className="font-semibold" to={`/customers/${c.id}`}>{fullName(c)}</Link> },
            { title: 'Number', dataIndex: 'customer_number' },
            { title: 'Phone', dataIndex: 'phone' },
            { title: 'Branch', render: (c) => branchName(c.home_branch_id) },
            { title: 'Status', render: (c) => <StatusTag value={c.status} /> },
            { title: 'Joined', render: (c) => formatDate(c.created_at) },
          ]}
        />
        {query.hasNextPage && (
          <div className="flex justify-center">
            <LoadingButton variant="outline" onClick={() => void query.fetchNextPage()} loading={query.isFetchingNextPage}>
              Load more
            </LoadingButton>
          </div>
        )}
      </Panel>
    </>
  )
}
