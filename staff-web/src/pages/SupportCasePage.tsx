import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '../api'
import type { ChatAction, ChatCard, ChatMessage, SupportCase } from '../api/types'
import { ConfirmButton, DetailList, ErrorAlert, LoadingButton, Note, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { CaseStatusTag, CustomerRef } from '../components/SupportBits'
import { Skeleton } from '../components/ui/skeleton'
import { Textarea } from '../components/ui/textarea'
import { errorCode, errorMessage } from '../lib/errors'
import { formatDateTime, humanize } from '../lib/format'
import { useStaffNames } from '../lib/hooks'
import { formatMoney } from '../lib/money'
import { notify } from '../lib/notify'
import { cn } from '../lib/utils'

/** The most a reply may be, as the backend checks it. */
const REPLY_MAX = 2000

const actionLabels: Record<string, string> = {
  open_loan: 'Open the loan',
  pay_loan: 'Pay the loan',
  open_card: 'Open the card',
  freeze_card: 'Freeze the card',
  open_statement: 'Open a statement',
  set_limits: 'Set limits',
  send_money: 'Send money',
  pay_bill: 'Pay a bill',
  withdraw: 'Withdraw',
  talk_to_person: 'Talk to a person',
}

/** One support case: the customer's whole chat with BOT, and a reply from a person. */
export function SupportCasePage() {
  const { id = '' } = useParams()
  const queryClient = useQueryClient()
  const { staffName } = useStaffNames()
  const [text, setText] = useState('')
  // Every read is audited by the backend, so this page reads on open and on
  // Refresh only: not on a timer, nor when the window gets focus back.
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['support-case', id],
    queryFn: () => api.supportCase(id),
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  const settled = (msg: string) => () => {
    notify.success(msg)
    void refetch()
    void queryClient.invalidateQueries({ queryKey: ['support-cases'] })
  }
  const failed = (err: unknown) => {
    notify.error(errorMessage(err))
    if (errorCode(err) === 'case_closed') void refetch()
  }
  const reply = useMutation({
    mutationFn: (t: string) => api.replyToCase(id, t),
    onSuccess: () => {
      setText('')
      settled('Sent: it is in the customer’s chat')()
    },
    onError: failed,
  })
  const close = useMutation({
    mutationFn: () => api.closeCase(id),
    onSuccess: settled('Closed: the customer is back with BOT Assistant'),
    onError: failed,
  })

  if (isLoading) return <Skeleton className="h-64 w-full rounded-lg" />
  if (error || !data) return <ErrorAlert error={error ?? new Error('Case not found')} />

  const closed = data.status === 'closed'
  const trimmed = text.trim()
  const send = () => {
    if (trimmed && trimmed.length <= REPLY_MAX && !reply.isPending) reply.mutate(trimmed)
  }

  return (
    <>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            {data.subject || 'Support case'}
            <CaseStatusTag status={data.status} />
          </span>
        }
        subtitle={<Link to="/support">← Support queue</Link>}
        extra={
          <>
            <LoadingButton variant="outline" onClick={() => void refetch()} loading={isFetching && !reply.isPending}>
              Refresh
            </LoadingButton>
            {!closed && (
              <ConfirmButton
                variant="outline"
                title="Close this case?"
                description="The customer goes back to BOT Assistant. Close it once they have their answer."
                confirmLabel="Close case"
                loading={close.isPending}
                onConfirm={() => close.mutateAsync().catch(() => {})}
              >
                Close case
              </ConfirmButton>
            )}
          </>
        }
      />
      <div className="grid gap-4">
        <Panel>
          <DetailList
            columns={3}
            className="xl:grid-cols-4"
            items={[
              { label: 'Customer', children: <CustomerRef id={data.customer_id} /> },
              { label: 'Opened', children: formatDateTime(data.opened_at) },
              { label: 'Language', children: data.locale === 'sw' ? 'Swahili' : 'English' },
              {
                label: closed ? 'Closed' : 'Last activity',
                children: closed ? `${formatDateTime(data.closed_at)} by ${closedBy(data, staffName)}` : formatDateTime(data.updated_at),
              },
            ]}
          />
        </Panel>
        <Panel title="Chat" className="bg-[#FBF8F3]">
          <Transcript messages={data.messages ?? []} />
        </Panel>
        <Panel>
          {closed ? (
            <Note title="This case is closed">The customer is back with BOT Assistant. If they tap Person again, a new case opens.</Note>
          ) : (
            <div className="grid gap-2">
              <Textarea
                aria-label="Reply"
                placeholder="Write to the customer. It reaches their chat signed with your first name."
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                    e.preventDefault()
                    send()
                  }
                }}
                rows={3}
                className="max-h-64 min-h-20"
                maxLength={REPLY_MAX}
              />
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs text-muted-foreground">
                  Ctrl+Enter sends · {text.length} / {REPLY_MAX}
                </span>
                <LoadingButton onClick={send} disabled={!trimmed} loading={reply.isPending}>
                  Send reply
                </LoadingButton>
              </div>
            </div>
          )}
        </Panel>
      </div>
    </>
  )
}

function closedBy(c: SupportCase, staffName: (id?: string | null) => string): string {
  if (!c.closed_by) return '—'
  return c.closed_by === 'customer' ? 'the customer' : staffName(c.closed_by)
}

/** Transcript is the chat as the customer saw it: theirs on the right, BOT's and staff's on the left, notes centred. */
function Transcript({ messages }: { messages: ChatMessage[] }) {
  if (messages.length === 0) return <p className="m-0 text-muted-foreground">No messages yet.</p>
  return (
    <div className="flex flex-col gap-3" role="log" aria-label="Chat">
      {messages.map((m) => (m.role === 'system' ? <SystemLine key={m.id} m={m} /> : <Bubble key={m.id} m={m} />))}
    </div>
  )
}

function SystemLine({ m }: { m: ChatMessage }) {
  return (
    <p data-role="system" className="m-0 px-[15%] text-xs text-muted-foreground" style={{ textAlign: 'center' }}>
      {m.text} · {formatDateTime(m.at)}
    </p>
  )
}

function Bubble({ m }: { m: ChatMessage }) {
  const mine = m.role === 'customer'
  const who = mine ? 'Customer' : m.role === 'staff' ? `${m.staff_name || 'Staff'} (staff)` : 'BOT Assistant'
  return (
    // Which side a message sits on is its meaning, so it's set inline, not left to a class.
    <div className="flex flex-col" style={{ alignItems: mine ? 'flex-end' : 'flex-start' }} data-role={m.role}>
      <span className="mb-0.5 text-xs text-muted-foreground">
        {who} · {formatDateTime(m.at)}
      </span>
      <div
        className={cn(
          'max-w-[70%] rounded-[18px] px-3.5 py-2.5 break-words whitespace-pre-wrap',
          mine
            ? 'rounded-br-[6px] bg-primary text-primary-foreground'
            : cn('rounded-bl-[6px] border bg-card', m.role === 'staff' ? 'border-ember' : 'border-border'),
        )}
      >
        {m.text}
        {(m.cards ?? []).map((c) => (
          <ChatCardView key={`${c.kind}:${c.id}`} card={c} />
        ))}
        {(m.actions ?? []).length > 0 && (
          <div className="mt-2 flex flex-wrap gap-1">
            {(m.actions ?? []).map((a, i) => (
              <ActionTag key={i} action={a} />
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function ActionTag({ action }: { action: ChatAction }) {
  return (
    <span className="rounded-full border bg-muted px-2.5 py-0.5 text-xs text-foreground">
      Button: {actionLabels[action.kind] ?? humanize(action.kind)}
    </span>
  )
}

const str = (v: unknown) => (typeof v === 'string' ? v : '')
const num = (v: unknown) => (typeof v === 'number' ? v : undefined)
const money = (d: Record<string, unknown>, key: string) => {
  const n = num(d[key])
  return n === undefined ? '' : formatMoney(n, str(d.currency) || 'TZS')
}

/** ChatCardView is what BOT showed: core's own record, in a line or two, linked where the portal has a page for it. */
function ChatCardView({ card }: { card: ChatCard }) {
  const d = card.data ?? {}
  let title: ReactNode = humanize(card.kind)
  let sub = ''
  switch (card.kind) {
    case 'loan': {
      const product = (d.product as { name?: string } | undefined)?.name ?? 'Loan'
      title = <Link to={`/loans/${card.id}`}>{`${product} · ${str(d.number)}`}</Link>
      sub = [`Instalment ${money(d, 'instalment')}`, str(d.status) && humanize(str(d.status))].filter(Boolean).join(' · ')
      break
    }
    case 'account': {
      const product = (d.product as { name?: string } | undefined)?.name ?? 'Account'
      title = <Link to={`/accounts/${card.id}`}>{`${product} · ${str(d.account_number)}`}</Link>
      sub = money(d, 'balance') ? `Balance ${money(d, 'balance')}` : ''
      break
    }
    case 'card':
      title = `Card ending ${str(d.last4)}`
      sub = [str(d.name), d.frozen === true ? 'Frozen' : str(d.status) && humanize(str(d.status))].filter(Boolean).join(' · ')
      break
    case 'payment':
      title = str(d.payee_name) || str(d.target_name) || str(d.target) || 'Payment'
      sub = [money(d, 'amount'), str(d.status) && humanize(str(d.status)), formatDateTime(str(d.created_at) || null)].join(' · ')
      break
    case 'transaction':
      title = str(d.description) || 'Transaction'
      sub = `${d.direction === 'credit' ? '+' : '−'}${money(d, 'amount')} · ${formatDateTime(str(d.at) || null)}`
      break
  }
  return (
    <div data-card={card.kind} className="mt-2 rounded-md border bg-background px-3 py-2 text-foreground">
      <div className="text-[11px] tracking-wide text-muted-foreground uppercase">{humanize(card.kind)}</div>
      <div className="font-semibold">{title}</div>
      {sub && <div className="text-xs text-muted-foreground">{sub}</div>}
    </div>
  )
}
