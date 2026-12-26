import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Descriptions, Flex, Input, Popconfirm, Skeleton, Space, Tag, Typography } from 'antd'
import { useState, type CSSProperties, type ReactNode } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '../api'
import type { ChatAction, ChatCard, ChatMessage, SupportCase } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { CaseStatusTag, CustomerRef } from '../components/SupportBits'
import { errorCode, errorMessage } from '../lib/errors'
import { formatDateTime, humanize } from '../lib/format'
import { useStaffNames } from '../lib/hooks'
import { formatMoney } from '../lib/money'
import { brand } from '../theme'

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
  const { message } = App.useApp()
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
    message.success(msg)
    void refetch()
    void queryClient.invalidateQueries({ queryKey: ['support-cases'] })
  }
  const failed = (err: unknown) => {
    message.error(errorMessage(err))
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

  if (isLoading) return <Skeleton active />
  if (error || !data) return <Alert type="error" showIcon title={errorMessage(error)} />

  const closed = data.status === 'closed'
  const trimmed = text.trim()
  const send = () => {
    if (trimmed && trimmed.length <= REPLY_MAX && !reply.isPending) reply.mutate(trimmed)
  }

  return (
    <>
      <PageHeader
        title={
          <Space>
            {data.subject || 'Support case'}
            <CaseStatusTag status={data.status} />
          </Space>
        }
        subtitle={<Link to="/support">← Support queue</Link>}
        extra={
          <Space>
            <Button onClick={() => void refetch()} loading={isFetching && !reply.isPending}>Refresh</Button>
            {!closed && (
              <Popconfirm
                title="Close this case?"
                description="The customer goes back to BOT Assistant. Close it once they have their answer."
                okText="Close case"
                onConfirm={() => close.mutateAsync().catch(() => {})}
              >
                <Button danger loading={close.isPending}>Close case</Button>
              </Popconfirm>
            )}
          </Space>
        }
      />
      <Card size="small" style={{ marginBottom: 16 }}>
        <Descriptions size="small" column={{ xs: 1, sm: 2, xl: 4 }}>
          <Descriptions.Item label="Customer"><CustomerRef id={data.customer_id} /></Descriptions.Item>
          <Descriptions.Item label="Opened">{formatDateTime(data.opened_at)}</Descriptions.Item>
          <Descriptions.Item label="Language">{data.locale === 'sw' ? 'Swahili' : 'English'}</Descriptions.Item>
          <Descriptions.Item label={closed ? 'Closed' : 'Last activity'}>
            {closed ? `${formatDateTime(data.closed_at)} by ${closedBy(data, staffName)}` : formatDateTime(data.updated_at)}
          </Descriptions.Item>
        </Descriptions>
      </Card>
      <Card title="Chat" styles={{ body: { background: '#f7f7f5' } }}>
        <Transcript messages={data.messages ?? []} />
      </Card>
      <Card style={{ marginTop: 16 }}>
        {closed ? (
          <Alert
            type="info"
            showIcon
            title="This case is closed"
            description="The customer is back with BOT Assistant. If they tap Person again, a new case opens."
          />
        ) : (
          <Flex vertical gap={8}>
            <Input.TextArea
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
              autoSize={{ minRows: 3, maxRows: 10 }}
              maxLength={REPLY_MAX}
              showCount
            />
            <Flex justify="space-between" align="center" style={{ marginTop: 12 }}>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>Ctrl+Enter sends</Typography.Text>
              <Button type="primary" onClick={send} disabled={!trimmed} loading={reply.isPending}>Send reply</Button>
            </Flex>
          </Flex>
        )}
      </Card>
    </>
  )
}

function closedBy(c: SupportCase, staffName: (id?: string | null) => string): string {
  if (!c.closed_by) return '—'
  return c.closed_by === 'customer' ? 'the customer' : staffName(c.closed_by)
}

/** Transcript is the chat as the customer saw it: theirs on the right, BOT's and staff's on the left, notes centred. */
function Transcript({ messages }: { messages: ChatMessage[] }) {
  if (messages.length === 0) return <Typography.Text type="secondary">No messages yet.</Typography.Text>
  return (
    <Flex vertical gap={12} role="log" aria-label="Chat">
      {messages.map((m) => (m.role === 'system' ? <SystemLine key={m.id} m={m} /> : <Bubble key={m.id} m={m} />))}
    </Flex>
  )
}

function SystemLine({ m }: { m: ChatMessage }) {
  return (
    <Typography.Text type="secondary" data-role="system" style={{ textAlign: 'center', fontSize: 12, padding: '0 15%' }}>
      {m.text} · {formatDateTime(m.at)}
    </Typography.Text>
  )
}

function Bubble({ m }: { m: ChatMessage }) {
  const mine = m.role === 'customer'
  const who = mine ? 'Customer' : m.role === 'staff' ? `${m.staff_name || 'Staff'} (staff)` : 'BOT Assistant'
  const style: CSSProperties = {
    maxWidth: '70%',
    padding: '8px 12px',
    borderRadius: 12,
    whiteSpace: 'pre-wrap',
    overflowWrap: 'anywhere',
    ...(mine
      ? { background: brand.green, color: '#fff', borderBottomRightRadius: 4 }
      : { background: '#fff', border: `1px solid ${m.role === 'staff' ? brand.gold : '#e5e5e0'}`, borderBottomLeftRadius: 4 }),
  }
  return (
    <Flex vertical align={mine ? 'flex-end' : 'flex-start'} data-role={m.role}>
      <Typography.Text type="secondary" style={{ fontSize: 12, marginBottom: 2 }}>
        {who} · {formatDateTime(m.at)}
      </Typography.Text>
      <div style={style}>
        {m.text}
        {(m.cards ?? []).map((c) => <ChatCardView key={`${c.kind}:${c.id}`} card={c} />)}
        {(m.actions ?? []).length > 0 && (
          <Flex gap={4} wrap style={{ marginTop: 8 }}>
            {(m.actions ?? []).map((a, i) => <ActionTag key={i} action={a} />)}
          </Flex>
        )}
      </div>
    </Flex>
  )
}

function ActionTag({ action }: { action: ChatAction }) {
  return <Tag style={{ marginInlineEnd: 0 }}>Button: {actionLabels[action.kind] ?? humanize(action.kind)}</Tag>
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
    <div
      data-card={card.kind}
      style={{ marginTop: 8, padding: '6px 10px', border: '1px solid #e5e5e0', borderRadius: 8, background: '#fafaf8' }}
    >
      <Typography.Text type="secondary" style={{ fontSize: 11, textTransform: 'uppercase', letterSpacing: 0.5 }}>
        {humanize(card.kind)}
      </Typography.Text>
      <div style={{ fontWeight: 600 }}>{title}</div>
      {sub && <Typography.Text type="secondary" style={{ fontSize: 12 }}>{sub}</Typography.Text>}
    </div>
  )
}
