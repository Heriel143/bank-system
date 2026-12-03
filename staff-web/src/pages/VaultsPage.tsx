import { PlusOutlined } from '@ant-design/icons'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Col, Form, Input, Modal, Row, Select, Statistic, Typography } from 'antd'
import { useState } from 'react'
import { api } from '../api'
import type { Vault } from '../api/types'
import { useMe } from '../auth/context'
import { ClosedTills } from '../components/ClosedTills'
import { MoneyInput } from '../components/MoneyInput'
import { moneyRules } from '../lib/moneyRules'
import { PageHeader } from '../components/PageHeader'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { useBranches } from '../lib/hooks'
import { formatMoney, parseMoney } from '../lib/money'
import { brand } from '../theme'

interface CashInValues {
  branch_id: string
  currency: string
  amount: string
  note?: string
}

/** CashInButton records cash arriving at a vault: from the central bank, say. */
function CashInButton() {
  const me = useMe()
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const branches = useBranches()
  const [open, setOpen] = useState(false)
  const [form] = Form.useForm<CashInValues>()
  const currency = Form.useWatch('currency', form) ?? 'TZS'
  const cashIn = useMutation({
    mutationFn: (v: CashInValues) =>
      api.vaultCashIn(v.branch_id, v.currency, parseMoney(v.amount, v.currency)!, v.note ?? ''),
    onSuccess: (t) => {
      setOpen(false)
      message.success(`${formatMoney(t.amount, t.currency)} into the vault`)
      void queryClient.invalidateQueries({ queryKey: ['vaults'] })
    },
    onError: (err) => !applyFieldErrors(form, err) && message.error(errorMessage(err)),
  })
  return (
    <>
      <Button type="primary" icon={<PlusOutlined />} onClick={() => { form.resetFields(); setOpen(true) }}>
        Cash in
      </Button>
      <Modal open={open} title="Cash into a vault" okText="Record cash-in" okButtonProps={{ loading: cashIn.isPending }}
        onOk={() => form.submit()} onCancel={() => setOpen(false)} destroyOnHidden>
        <Form<CashInValues> form={form} layout="vertical" preserve={false} onFinish={(v) => cashIn.mutate(v)}
          initialValues={{ branch_id: me.branch_id ?? undefined, currency: 'TZS' }}>
          <Form.Item name="branch_id" label="Branch" rules={[{ required: true, message: 'Choose a branch' }]}>
            <Select disabled={!!me.branch_id} options={(branches.data ?? []).map((b) => ({ value: b.id, label: `${b.name} (${b.code})` }))} />
          </Form.Item>
          <Form.Item name="currency" label="Currency">
            <Select options={[{ value: 'TZS' }, { value: 'USD' }]} />
          </Form.Item>
          <Form.Item name="amount" label="Amount" rules={moneyRules(currency)}>
            <MoneyInput currency={currency} />
          </Form.Item>
          <Form.Item name="note" label="Note">
            <Input maxLength={500} placeholder="Delivery from the central bank" />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}

export function VaultsPage() {
  const { branchName } = useBranches()
  const { data, isLoading, error } = useQuery({ queryKey: ['vaults'], queryFn: api.vaults })
  const byBranch = new Map<string, Vault[]>()
  for (const v of data ?? []) byBranch.set(v.branch_id, [...(byBranch.get(v.branch_id) ?? []), v])

  return (
    <>
      <PageHeader title="Vaults" subtitle="Cash held at each branch, by the ledger" extra={<CashInButton />} />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Row gutter={[16, 16]}>
        {isLoading && <Col span={24}><Card loading /></Col>}
        {!isLoading && byBranch.size === 0 && (
          <Col span={24}><Card><Typography.Text type="secondary">No vaults yet: the first cash-in opens one.</Typography.Text></Card></Col>
        )}
        {[...byBranch.entries()].map(([branchId, vaults]) => (
          <Col key={branchId} xs={24} md={12}>
            <Card title={branchName(branchId)}>
              <Row gutter={16}>
                {vaults.map((v) => (
                  <Col key={v.currency} span={12}>
                    <Statistic title={v.currency} value={formatMoney(v.balance, v.currency)} styles={{ content: { color: brand.green } }} />
                  </Col>
                ))}
              </Row>
            </Card>
          </Col>
        ))}
      </Row>
      <div style={{ marginTop: 16 }}>
        <ClosedTills showTeller />
      </div>
    </>
  )
}
