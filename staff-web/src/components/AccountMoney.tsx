import { DownloadOutlined, WarningOutlined } from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { Alert, App, Button, Card, Descriptions, Select, Space, Table, Tabs, Tooltip, Typography } from 'antd'
import { useState } from 'react'
import { api } from '../api'
import type { Account, Charge, StatementFormat, StatementLine } from '../api/types'
import { saveBlob } from '../lib/download'
import { errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { monthLabel, monthsSince } from '../lib/months'
import { Money } from './Money'
import { StatusTag } from './StatusTag'

function Statement({ account }: { account: Account }) {
  const { message } = App.useApp()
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
      message.error(errorMessage(err))
    } finally {
      setSaving(null)
    }
  }

  return (
    <>
      <Space wrap style={{ marginBottom: 16 }}>
        <Select
          aria-label="Statement month"
          value={month}
          onChange={setMonth}
          style={{ width: 180 }}
          options={months.map((m) => ({ value: m, label: monthLabel(m) }))}
        />
        <Button icon={<DownloadOutlined />} loading={saving === 'pdf'} onClick={() => void download('pdf')}>
          PDF
        </Button>
        <Button icon={<DownloadOutlined />} loading={saving === 'csv'} onClick={() => void download('csv')}>
          CSV
        </Button>
      </Space>
      {st.error && <Alert type="error" showIcon title={errorMessage(st.error)} />}
      {st.data && (
        <>
          <Descriptions size="small" column={{ xs: 1, sm: 2, xl: 4 }} style={{ marginBottom: 12 }}>
            <Descriptions.Item label="Opening"><Money amount={st.data.opening} currency={st.data.currency} /></Descriptions.Item>
            <Descriptions.Item label="Money in"><Money amount={st.data.money_in} currency={st.data.currency} /></Descriptions.Item>
            <Descriptions.Item label="Money out"><Money amount={st.data.money_out} currency={st.data.currency} /></Descriptions.Item>
            <Descriptions.Item label="Closing"><Money amount={st.data.closing} currency={st.data.currency} /></Descriptions.Item>
          </Descriptions>
          {st.data.truncated && (
            <Alert type="warning" showIcon style={{ marginBottom: 12 }}
              title="This month has too many lines to show them all: download the CSV for every line." />
          )}
        </>
      )}
      <Table<StatementLine & { key: number }>
        rowKey="key"
        size="small"
        loading={st.isLoading}
        // Lines have no ID of their own: their place in the statement is one.
        dataSource={(st.data?.lines ?? []).map((l, i) => ({ ...l, key: i }))}
        pagination={{ pageSize: 15, hideOnSinglePage: true }}
        locale={{ emptyText: `No money moved in ${monthLabel(month)}` }}
        columns={[
          { title: 'When', render: (_, l) => formatDateTime(l.at) },
          { title: 'Description', dataIndex: 'description' },
          { title: 'Amount', align: 'right', render: (_, l) => <Money amount={l.amount} currency={account.currency} signed /> },
          { title: 'Balance', align: 'right', render: (_, l) => <Money amount={l.balance} currency={account.currency} /> },
        ]}
      />
      {st.data && (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {st.data.product_name} · {st.data.branch_name} · generated {formatDateTime(st.data.generated_at)}
        </Typography.Text>
      )}
    </>
  )
}

function ChargeStatus({ c }: { c: Charge }) {
  if (c.status === 'unpaid') {
    return (
      <Tooltip title={c.failure_reason || 'The balance could not cover the fee, so it was not collected.'}>
        <Space size={4}>
          <WarningOutlined style={{ color: '#cf1322' }} />
          <StatusTag value="unpaid" />
        </Space>
      </Tooltip>
    )
  }
  if (c.status === 'failed' && c.failure_reason) {
    return <Tooltip title={c.failure_reason}><span><StatusTag value="failed" /></span></Tooltip>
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
    <>
      {error && <Alert type="error" showIcon title={errorMessage(error)} />}
      {unpaid.length > 0 && (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 12 }}
          title={`${unpaid.length} monthly fee${unpaid.length > 1 ? 's' : ''} unpaid: the balance couldn't cover ${unpaid.length > 1 ? 'them' : 'it'}.`}
          description={unpaid.map((c) => monthLabel(c.period)).join(', ')}
        />
      )}
      <Table<Charge>
        rowKey="id"
        size="small"
        loading={isLoading}
        dataSource={data ?? []}
        pagination={{ pageSize: 12, hideOnSinglePage: true }}
        onRow={(c) => (c.status === 'unpaid' ? { style: { background: '#fff1f0' } } : {})}
        locale={{ emptyText: 'No interest or fees yet: they come at month-end.' }}
        columns={[
          { title: 'Month', render: (_, c) => monthLabel(c.period) },
          { title: 'Kind', render: (_, c) => label(c.kind) },
          { title: 'Gross', align: 'right', render: (_, c) => <Money amount={c.gross} currency={account.currency} /> },
          {
            title: <Tooltip title="10% withholding tax on interest">Tax</Tooltip>,
            align: 'right',
            render: (_, c) => (c.kind === 'interest' ? <Money amount={c.tax} currency={account.currency} /> : '—'),
          },
          {
            title: 'Net',
            align: 'right',
            render: (_, c) => (
              <Money amount={c.kind === 'interest' ? c.net : -c.net} currency={account.currency} signed={c.status === 'posted'} />
            ),
          },
          { title: 'Status', render: (_, c) => <ChargeStatus c={c} /> },
          { title: 'Posted', render: (_, c) => formatDateTime(c.posted_at) },
        ]}
      />
    </>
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
    <Card
      title="Statements, interest and fees"
      extra={
        accounts.length > 1 && (
          <Select
            aria-label="Account"
            value={account.id}
            onChange={setPicked}
            style={{ minWidth: 260 }}
            options={accounts.map((a) => ({ value: a.id, label: `${a.account_number} · ${a.product.name}` }))}
          />
        )
      }
    >
      <Tabs
        // A new account starts at its own latest month.
        key={account.id}
        items={[
          { key: 'statement', label: 'Statement', children: <Statement account={account} /> },
          { key: 'charges', label: 'Interest and fees', children: <Charges account={account} /> },
        ]}
      />
    </Card>
  )
}
