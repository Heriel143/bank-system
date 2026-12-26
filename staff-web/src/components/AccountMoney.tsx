import { useQuery } from '@tanstack/react-query'
import { Download, TriangleAlert } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { api } from '../api'
import type { Account, Charge, StatementFormat, StatementLine } from '../api/types'
import { saveBlob } from '../lib/download'
import { errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { monthLabel, monthsSince } from '../lib/months'
import { notify } from '../lib/notify'
import { DataTable } from './DataTable'
import { DetailList, ErrorAlert, LoadingButton, Note, Panel } from './kit'
import { Money } from './Money'
import { StatusTag } from './StatusTag'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from './ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip'

function Statement({ account }: { account: Account }) {
  const months = monthsSince(account.opened_at)
  const [month, setMonth] = useState(months[0])
  const [saving, setSaving] = useState<StatementFormat | null>(null)
  const st = useQuery({
    queryKey: ['statement', account.id, month],
    queryFn: () => api.statement(account.id, month),
  })

  const download = async (format: StatementFormat) => {
    setSaving(format)
    try {
      const blob = await api.statementFile(account.id, month, format)
      saveBlob(blob, `statement-${account.account_number}-${month}.${format}`)
    } catch (err) {
      notify.error(errorMessage(err))
    } finally {
      setSaving(null)
    }
  }

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap gap-2">
        <Select value={month} onValueChange={setMonth}>
          <SelectTrigger className="w-[190px] rounded-full" aria-label="Statement month">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {months.map((m) => (
              <SelectItem key={m} value={m}>{monthLabel(m)}</SelectItem>
            ))}
          </SelectContent>
        </Select>
        {(['pdf', 'csv'] as const).map((f) => (
          <LoadingButton key={f} variant="outline" loading={saving === f} onClick={() => void download(f)}>
            {saving !== f && <Download aria-hidden="true" />} {f.toUpperCase()}
          </LoadingButton>
        ))}
      </div>
      <ErrorAlert error={st.error} />
      {st.data && (
        <>
          <DetailList
            columns={3}
            className="lg:grid-cols-4"
            items={[
              { label: 'Opening', children: <Money amount={st.data.opening} currency={st.data.currency} /> },
              { label: 'Money in', children: <Money amount={st.data.money_in} currency={st.data.currency} /> },
              { label: 'Money out', children: <Money amount={st.data.money_out} currency={st.data.currency} /> },
              { label: 'Closing', children: <Money amount={st.data.closing} currency={st.data.currency} /> },
            ]}
          />
          {st.data.truncated && (
            <Note tone="wait" title="This month has too many lines to show them all: download the CSV for every line." />
          )}
        </>
      )}
      <DataTable<StatementLine & { key: number }>
        rowKey="key"
        loading={st.isLoading}
        // Lines have no ID of their own: their place in the statement is one.
        rows={(st.data?.lines ?? []).map((l, i) => ({ ...l, key: i }))}
        pageSize={15}
        empty={`No money moved in ${monthLabel(month)}`}
        columns={[
          { title: 'When', render: (l) => formatDateTime(l.at) },
          { title: 'Description', wrap: true, dataIndex: 'description' },
          { title: 'Amount', align: 'right', render: (l) => <Money amount={l.amount} currency={account.currency} signed /> },
          { title: 'Balance', align: 'right', render: (l) => <Money amount={l.balance} currency={account.currency} /> },
        ]}
      />
      {st.data && (
        <p className="m-0 text-xs text-muted-foreground">
          {st.data.product_name} · {st.data.branch_name} · generated {formatDateTime(st.data.generated_at)}
        </p>
      )}
    </div>
  )
}

function WithTip({ tip, children }: { tip: string; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0} className="inline-flex items-center gap-1">
          {children}
        </span>
      </TooltipTrigger>
      <TooltipContent>{tip}</TooltipContent>
    </Tooltip>
  )
}

function ChargeStatus({ c }: { c: Charge }) {
  if (c.status === 'unpaid') {
    return (
      <WithTip tip={c.failure_reason || 'The balance could not cover the fee, so it was not collected.'}>
        <TriangleAlert className="size-4 text-destructive" aria-hidden="true" />
        <StatusTag value="unpaid" />
      </WithTip>
    )
  }
  if (c.status === 'failed' && c.failure_reason) {
    return (
      <WithTip tip={c.failure_reason}>
        <StatusTag value="failed" />
      </WithTip>
    )
  }
  return <StatusTag value={c.status} />
}

function Charges({ account }: { account: Account }) {
  const { data, isLoading, error } = useQuery({
    queryKey: ['charges', account.id],
    queryFn: () => api.accountCharges(account.id),
  })
  const unpaid = (data ?? []).filter((c) => c.status === 'unpaid')
  return (
    <div className="grid gap-4">
      <ErrorAlert error={error} />
      {unpaid.length > 0 && (
        <Note
          tone="bad"
          title={`${unpaid.length} monthly fee${unpaid.length > 1 ? 's' : ''} unpaid: the balance couldn't cover ${unpaid.length > 1 ? 'them' : 'it'}.`}
        >
          {unpaid.map((c) => monthLabel(c.period)).join(', ')}
        </Note>
      )}
      <DataTable<Charge>
        rowKey="id"
        loading={isLoading}
        rows={data ?? []}
        pageSize={12}
        rowClassName={(c) => (c.status === 'unpaid' ? 'bg-bad/50' : undefined)}
        empty="No interest or fees yet: they come at month-end."
        columns={[
          { title: 'Month', render: (c) => monthLabel(c.period) },
          { title: 'Kind', render: (c) => label(c.kind) },
          { title: 'Gross', align: 'right', render: (c) => <Money amount={c.gross} currency={account.currency} /> },
          {
            title: <WithTip tip="10% withholding tax on interest">Tax</WithTip>,
            align: 'right',
            render: (c) => (c.kind === 'interest' ? <Money amount={c.tax} currency={account.currency} /> : '—'),
          },
          {
            title: 'Net',
            align: 'right',
            render: (c) => (
              <Money amount={c.kind === 'interest' ? c.net : -c.net} currency={account.currency} signed={c.status === 'posted'} />
            ),
          },
          { title: 'Status', render: (c) => <ChargeStatus c={c} /> },
          { title: 'Posted', render: (c) => formatDateTime(c.posted_at) },
        ]}
      />
    </div>
  )
}

/**
 * AccountMoney is an account's statements and its interest and fee history.
 * Given several accounts (a customer's), it lets you pick one.
 */
export function AccountMoney({ accounts }: { accounts: Account[] }) {
  const [picked, setPicked] = useState<string>()
  const account = accounts.find((a) => a.id === picked) ?? accounts[0]
  if (!account) return null
  return (
    <Panel
      title="Statements, interest and fees"
      extra={
        accounts.length > 1 && (
          <Select value={account.id} onValueChange={setPicked}>
            <SelectTrigger className="min-w-[260px] rounded-full" aria-label="Account">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {accounts.map((a) => (
                <SelectItem key={a.id} value={a.id}>{`${a.account_number} · ${a.product.name}`}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        )
      }
    >
      {/* A new account starts at its own latest month. */}
      <Tabs key={account.id} defaultValue="statement">
        <TabsList className="rounded-full">
          <TabsTrigger value="statement" className="rounded-full">Statement</TabsTrigger>
          <TabsTrigger value="charges" className="rounded-full">Interest and fees</TabsTrigger>
        </TabsList>
        <TabsContent value="statement" className="pt-2">
          <Statement account={account} />
        </TabsContent>
        <TabsContent value="charges" className="pt-2">
          <Charges account={account} />
        </TabsContent>
      </Tabs>
    </Panel>
  )
}
