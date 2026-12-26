import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Flex, Space, Table, Tag, Tooltip, Typography } from 'antd'
import { Link } from 'react-router'
import { api } from '../api'
import type { Transfer } from '../api/types'
import { Money } from '../components/Money'
import { PageHeader } from '../components/PageHeader'
import { ReasonButton } from '../components/ReasonButton'
import { errorMessage } from '../lib/errors'
import { formatDateTime, label } from '../lib/format'
import { formatMoney } from '../lib/money'
import { riskReason } from '../lib/risk'

function Reasons({ codes }: { codes?: string[] }) {
  if (!codes?.length) return <Typography.Text type="secondary">—</Typography.Text>
  return (
    <Flex vertical gap={6}>
      {codes.map((code) => {
        const r = riskReason(code)
        return (
          <div key={code}>
            <Tooltip title={code}>
              <Tag color="orange">{r.title}</Tag>
            </Tooltip>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {r.explanation}
            </Typography.Text>
          </div>
        )
      })}
    </Flex>
  )
}

function Summary({ t }: { t: Transfer }) {
  return (
    <p>
      {formatMoney(t.amount, t.currency)} from {t.from_account_number} to {t.to_name} ({t.to_account_number})
    </p>
  )
}

/** Customer transfers the risk rules held, waiting for a reviewer. */
export function TransferReviewsPage() {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const { data, isLoading, error, refetch, isFetching } = useQuery({
    queryKey: ['transfer-reviews'],
    queryFn: api.transferReviews,
    refetchInterval: 15_000,
  })
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['transfer-reviews'] })

  return (
    <>
      <PageHeader
        title="Transfer reviews"
        subtitle="Customer transfers held by the risk rules. Approving sends the money; rejecting returns it to the sender."
        extra={<Button onClick={() => void refetch()} loading={isFetching}>Refresh</Button>}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<Transfer>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={false}
          scroll={{ x: 1000 }}
          locale={{ emptyText: 'No transfers are waiting for review.' }}
          columns={[
            { title: 'Sent', width: 150, render: (_, t) => formatDateTime(t.created_at) },
            {
              title: 'From',
              render: (_, t) => <Link to={`/accounts/${t.from_account_id}`}>{t.from_account_number ?? 'Open'}</Link>,
            },
            {
              title: 'To',
              render: (_, t) => (
                <>
                  <div>{t.to_name || '—'}</div>
                  <Typography.Text type="secondary" style={{ fontSize: 12, whiteSpace: 'nowrap' }}>
                    {t.to_account_number}
                  </Typography.Text>
                </>
              ),
            },
            {
              title: 'Amount',
              align: 'right',
              render: (_, t) => (
                <>
                  <Money amount={t.amount} currency={t.currency} />
                  <br />
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    fee {formatMoney(t.fee, t.currency)}
                  </Typography.Text>
                </>
              ),
            },
            { title: 'Note', render: (_, t) => t.note || '—' },
            { title: 'Why it was held', width: 360, render: (_, t) => <Reasons codes={t.risk_reasons} /> },
            {
              title: '',
              align: 'right',
              fixed: 'right',
              render: (_, t) => (
                <Space>
                  <ReasonButton
                    label="Approve"
                    title="Approve transfer"
                    okText="Approve"
                    required={false}
                    buttonProps={{ type: 'primary', size: 'small' }}
                    description={<Summary t={t} />}
                    onConfirm={(reason) =>
                      api.approveTransfer(t.id, reason).then(
                        (done) => {
                          if (done.status === 'failed') {
                            message.error(`Approved, but it failed: ${done.failure_reason ?? 'unknown reason'}`)
                          } else {
                            message.success(`Approved: ${label(done.status).toLowerCase()}`)
                          }
                          void refresh()
                        },
                        (err) => {
                          void refresh()
                          throw err
                        },
                      )
                    }
                  />
                  <ReasonButton
                    label="Reject"
                    title="Reject transfer"
                    okText="Reject"
                    danger
                    buttonProps={{ size: 'small' }}
                    description={<Summary t={t} />}
                    onConfirm={(reason) =>
                      api.rejectTransfer(t.id, reason).then(() => {
                        message.success('Rejected: the money stays with the sender')
                        void refresh()
                      })
                    }
                  />
                </Space>
              ),
            },
          ]}
        />
      </Card>
    </>
  )
}
