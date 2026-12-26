import { ArrowDownOutlined, ArrowUpOutlined, LockOutlined, PlusOutlined, SearchOutlined } from '@ant-design/icons'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Empty,
  Form,
  Input,
  Modal,
  Result,
  Row,
  Segmented,
  Select,
  Space,
  Statistic,
  Table,
  Typography,
} from 'antd'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, type CashResult } from '../api'
import { ApiError } from '../api/client'
import type { Account, CashTransaction, Till } from '../api/types'
import { ClosedTills } from '../components/ClosedTills'
import { Money } from '../components/Money'
import { MoneyInput } from '../components/MoneyInput'
import { moneyRules } from '../lib/moneyRules'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { formatMoney, parseMoney } from '../lib/money'
import { brand } from '../theme'

const currencies = ['TZS', 'USD']

function useRefreshTeller() {
  const queryClient = useQueryClient()
  return () => {
    void queryClient.invalidateQueries({ queryKey: ['tills'] })
    void queryClient.invalidateQueries({ queryKey: ['till'] })
    void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
  }
}

/** TillMoveButton asks the vault for a float, or returns cash to it. */
function TillMoveButton({ till, kind }: { till: Till; kind: 'float' | 'return' }) {
  const { message } = App.useApp()
  const refresh = useRefreshTeller()
  const [open, setOpen] = useState(false)
  const [form] = Form.useForm<{ amount: string; note?: string }>()
  const move = useMutation({
    mutationFn: (v: { amount: string; note?: string }) => {
      const amount = parseMoney(v.amount, till.currency)!
      return kind === 'float'
        ? api.requestFloat(till.currency, amount, v.note ?? '')
        : api.returnCash(till.currency, amount, v.note ?? '')
    },
    onSuccess: (ct) => {
      setOpen(false)
      refresh()
      message.success(
        ct.status === 'pending_approval'
          ? `${label(ct.kind)} of ${formatMoney(ct.amount, ct.currency)} sent to the branch manager for approval`
          : `${label(ct.kind)} of ${formatMoney(ct.amount, ct.currency)}: ${label(ct.status)}`,
      )
    },
    onError: (err) => !applyFieldErrors(form, err) && message.error(errorMessage(err)),
  })
  const title = kind === 'float' ? 'Request a float from the vault' : 'Return cash to the vault'
  return (
    <>
      <Button icon={kind === 'float' ? <ArrowDownOutlined /> : <ArrowUpOutlined />} onClick={() => { form.resetFields(); setOpen(true) }}>
        {kind === 'float' ? 'Request float' : 'Return cash'}
      </Button>
      <Modal open={open} title={title} okText="Send for approval" okButtonProps={{ loading: move.isPending }}
        onOk={() => form.submit()} onCancel={() => setOpen(false)} destroyOnHidden>
        <Form form={form} layout="vertical" onFinish={(v) => move.mutate(v)} preserve={false}>
          <Form.Item name="amount" label="Amount" rules={moneyRules(till.currency)}>
            <MoneyInput currency={till.currency} autoFocus />
          </Form.Item>
          <Form.Item name="note" label="Note">
            <Input maxLength={500} placeholder={kind === 'float' ? 'Morning float' : 'End of day'} />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}

/** CloseTillButton counts the drawer and closes the till, showing any variance. */
function CloseTillButton({ till }: { till: Till }) {
  const { message } = App.useApp()
  const refresh = useRefreshTeller()
  const [open, setOpen] = useState(false)
  const [closed, setClosed] = useState<Till | null>(null)
  const [form] = Form.useForm<{ counted: string }>()
  const counted = Form.useWatch('counted', form)
  const countedMinor = counted ? parseMoney(counted, till.currency) : null
  const close = useMutation({
    mutationFn: (minor: number) => api.closeTill(till.id, minor),
    // The till leaves the list once refreshed, so that waits for Done.
    onSuccess: (t) => setClosed(t),
    onError: (err) => !applyFieldErrors(form, err, { counted_amount: 'counted' }) && message.error(errorMessage(err)),
  })
  const done = () => {
    setOpen(false)
    if (closed) refresh()
    setClosed(null)
  }
  const variance = closed?.variance ?? 0
  return (
    <>
      <Button danger icon={<LockOutlined />} onClick={() => { form.resetFields(); setClosed(null); setOpen(true) }}>
        Close till
      </Button>
      <Modal
        open={open}
        title={`Close your ${till.currency} till`}
        okText={closed ? 'Done' : 'Close till'}
        okButtonProps={{ danger: !closed, loading: close.isPending }}
        cancelButtonProps={{ style: closed ? { display: 'none' } : undefined }}
        onOk={() => (closed ? done() : form.submit())}
        onCancel={done}
        destroyOnHidden
      >
        {closed ? (
          <Result
            status={variance === 0 ? 'success' : 'warning'}
            title={variance === 0 ? 'Till balanced' : variance < 0 ? 'Till short' : 'Till over'}
            subTitle={
              <Descriptions column={1} size="small" style={{ textAlign: 'left' }}>
                <Descriptions.Item label="Expected"><Money amount={closed.expected_amount} currency={till.currency} /></Descriptions.Item>
                <Descriptions.Item label="Counted"><Money amount={closed.counted_amount} currency={till.currency} /></Descriptions.Item>
                <Descriptions.Item label="Variance"><Money amount={variance} currency={till.currency} signed /></Descriptions.Item>
              </Descriptions>
            }
          />
        ) : (
          <>
            <Typography.Paragraph type="secondary">
              Count the cash in the drawer and enter the total. Any difference from what the ledger expects is
              posted as a shortage or an overage.
            </Typography.Paragraph>
            <Form form={form} layout="vertical" preserve={false}
              onFinish={(v) => close.mutate(parseMoney(v.counted, till.currency)!)}>
              <Form.Item name="counted" label="Cash counted" rules={moneyRules(till.currency, { allowZero: true })}>
                <MoneyInput currency={till.currency} autoFocus />
              </Form.Item>
            </Form>
            <Descriptions column={1} size="small">
              <Descriptions.Item label="Expected now"><Money amount={till.balance} currency={till.currency} /></Descriptions.Item>
              {countedMinor !== null && till.balance !== undefined && (
                <Descriptions.Item label="Variance">
                  <Money amount={countedMinor - till.balance} currency={till.currency} signed />
                </Descriptions.Item>
              )}
            </Descriptions>
          </>
        )}
      </Modal>
    </>
  )
}

function OpenTillButton({ open: openCurrencies }: { open: string[] }) {
  const { message } = App.useApp()
  const refresh = useRefreshTeller()
  const available = currencies.filter((c) => !openCurrencies.includes(c))
  const [currency, setCurrency] = useState<string | undefined>(undefined)
  const openTill = useMutation({
    mutationFn: (c: string) => api.openTill(c),
    onSuccess: (t) => {
      message.success(`${t.currency} till opened`)
      setCurrency(undefined)
      refresh()
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 409) refresh()
      message.error(errorMessage(err))
    },
  })
  if (available.length === 0) return null
  const chosen = currency ?? available[0]
  return (
    <Space.Compact>
      <Select value={chosen} onChange={setCurrency} options={available.map((c) => ({ value: c, label: c }))} style={{ width: 90 }} />
      <Button type="primary" icon={<PlusOutlined />} loading={openTill.isPending} onClick={() => openTill.mutate(chosen)}>
        Open till
      </Button>
    </Space.Compact>
  )
}

function TillCard({ till }: { till: Till }) {
  const movements = useQuery({ queryKey: ['till', till.id], queryFn: () => api.tillTransactions(till.id) })
  return (
    <Card
      title={<Space>{till.currency} till <StatusTag value={till.status} /></Space>}
      extra={<Typography.Text type="secondary">opened {formatDateTime(till.opened_at)}</Typography.Text>}
    >
      <Statistic
        title="In the drawer, by the ledger"
        value={till.balance === undefined ? '—' : formatMoney(till.balance, till.currency)}
        styles={{ content: { color: brand.green } }}
      />
      <Space wrap style={{ margin: '16px 0' }}>
        <TillMoveButton till={till} kind="float" />
        <TillMoveButton till={till} kind="return" />
        <CloseTillButton till={till} />
      </Space>
      <Table<CashTransaction>
        rowKey="id"
        size="small"
        loading={movements.isLoading}
        dataSource={movements.data ?? []}
        pagination={{ pageSize: 8, hideOnSinglePage: true }}
        locale={{ emptyText: 'No movements yet' }}
        columns={[
          { title: 'When', render: (_, t) => formatDateTime(t.created_at) },
          { title: 'Kind', render: (_, t) => label(t.kind) },
          { title: 'Amount', align: 'right', render: (_, t) => <Money amount={t.amount} currency={t.currency} /> },
          { title: 'Status', render: (_, t) => <StatusTag value={t.status} /> },
        ]}
      />
    </Card>
  )
}

/** Counter finds an account by number and takes cash in or pays it out. */
function Counter({ tills }: { tills: Till[] }) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const refresh = useRefreshTeller()
  const [number, setNumber] = useState('')
  const [direction, setDirection] = useState<'deposit' | 'withdrawal'>('deposit')
  const [last, setLast] = useState<CashResult | null>(null)
  const [form] = Form.useForm<{ amount: string; note?: string }>()
  const account = useQuery({
    queryKey: ['account-by-number', number],
    queryFn: () => api.accountByNumber(number),
    enabled: number !== '',
    retry: false,
  })
  const a: Account | undefined = account.data
  const till = a && tills.find((t) => t.currency === a.currency)

  const move = useMutation({
    mutationFn: (v: { amount: string; note?: string }) => {
      const amount = parseMoney(v.amount, a!.currency)!
      return direction === 'deposit' ? api.deposit(a!.id, amount, v.note ?? '') : api.withdraw(a!.id, amount, v.note ?? '')
    },
    onSuccess: (res) => {
      setLast(res)
      form.resetFields()
      refresh()
      void queryClient.invalidateQueries({ queryKey: ['account-by-number', number] })
      const what = `${label(res.transaction.kind)} of ${formatMoney(res.transaction.amount, res.transaction.currency)}`
      if (res.pending) message.warning(`${what} is waiting for the branch manager's approval`)
      else message.success(`${what} posted`)
    },
    onError: (err) => !applyFieldErrors(form, err) && message.error(errorMessage(err)),
  })

  return (
    <Card title="At the counter">
      <Input.Search
        placeholder="Account number"
        enterButton={<><SearchOutlined /> Find</>}
        allowClear
        inputMode="numeric"
        onSearch={(v) => {
          setNumber(v.replace(/\s/g, ''))
          setLast(null)
        }}
        style={{ maxWidth: 420 }}
      />
      {account.isFetching && !a && <Typography.Paragraph style={{ marginTop: 16 }}>Looking up…</Typography.Paragraph>}
      {account.error && (
        <Alert style={{ marginTop: 16 }} type="error" showIcon
          title={account.error instanceof ApiError && account.error.status === 404 ? 'No account with that number' : errorMessage(account.error)} />
      )}
      {a && (
        <>
          <Descriptions bordered size="small" column={{ xs: 1, md: 2 }} style={{ marginTop: 16 }}>
            <Descriptions.Item label="Account"><Link to={`/accounts/${a.id}`}>{a.account_number}</Link></Descriptions.Item>
            <Descriptions.Item label="Status"><StatusTag value={a.status} /></Descriptions.Item>
            <Descriptions.Item label="Product">{a.product.name}</Descriptions.Item>
            <Descriptions.Item label="Customer"><Link to={`/customers/${a.customer_id}`}>Open customer</Link></Descriptions.Item>
            <Descriptions.Item label="Balance"><Money amount={a.balance} currency={a.currency} /></Descriptions.Item>
            <Descriptions.Item label="Daily withdrawal limit">{formatMoney(a.product.daily_withdrawal_limit, a.currency)}</Descriptions.Item>
          </Descriptions>
          {!till ? (
            <Alert style={{ marginTop: 16 }} type="warning" showIcon title={`Open a ${a.currency} till to handle cash for this account.`} />
          ) : (
            <div style={{ marginTop: 16 }}>
              <Segmented
                value={direction}
                onChange={(v) => setDirection(v as 'deposit' | 'withdrawal')}
                options={[
                  { value: 'deposit', label: 'Deposit', icon: <ArrowDownOutlined /> },
                  { value: 'withdrawal', label: 'Withdrawal', icon: <ArrowUpOutlined /> },
                ]}
                style={{ marginBottom: 16 }}
              />
              <Form form={form} layout="vertical" onFinish={(v) => move.mutate(v)} style={{ maxWidth: 420 }}>
                <Form.Item name="amount" label="Amount" rules={moneyRules(a.currency)}
                  extra={direction === 'withdrawal' ? 'Large withdrawals wait for the branch manager.' : undefined}>
                  <MoneyInput currency={a.currency} />
                </Form.Item>
                <Form.Item name="note" label="Note">
                  <Input maxLength={500} />
                </Form.Item>
                <Button type="primary" htmlType="submit" loading={move.isPending} disabled={a.status !== 'active'}>
                  {direction === 'deposit' ? 'Take deposit' : 'Pay out'}
                </Button>
              </Form>
            </div>
          )}
          {last && (
            <Alert
              style={{ marginTop: 16 }}
              type={last.pending ? 'warning' : 'success'}
              showIcon
              title={last.pending ? 'Waiting for approval' : 'Posted'}
              description={
                last.pending
                  ? `This ${label(last.transaction.kind).toLowerCase()} of ${formatMoney(last.transaction.amount, last.transaction.currency)} is over the limit tellers may pay alone. Hand over the cash only once the branch manager approves it.`
                  : `${label(last.transaction.kind)} of ${formatMoney(last.transaction.amount, last.transaction.currency)} is in the ledger.`
              }
            />
          )}
        </>
      )}
    </Card>
  )
}

export function TellerPage() {
  const tills = useQuery({ queryKey: ['tills'], queryFn: api.tills })
  const open = tills.data ?? []
  return (
    <>
      <PageHeader title="Teller" subtitle="Your tills, and cash at the counter" extra={<OpenTillButton open={open.map((t) => t.currency)} />} />
      {tills.error && <Alert type="error" showIcon title={errorMessage(tills.error)} style={{ marginBottom: 16 }} />}
      <Row gutter={[16, 16]}>
        <Col xs={24} xl={12}>
          <Counter tills={open} />
        </Col>
        <Col xs={24} xl={12}>
          <Space direction="vertical" style={{ width: '100%' }} size={16}>
            {!tills.isLoading && open.length === 0 && (
              <Card><Empty description="No open till. Open one to start the day." /></Card>
            )}
            {open.map((t) => <TillCard key={t.id} till={t} />)}
            <ClosedTills />
          </Space>
        </Col>
      </Row>
    </>
  )
}
