import { PlusOutlined } from '@ant-design/icons'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { App, Button, Form, Modal, Radio, Space, Typography } from 'antd'
import { useState } from 'react'
import { api } from '../api'
import type { Customer } from '../api/types'
import { errorMessage } from '../lib/errors'
import { formatMoney } from '../lib/money'
import { fullName } from '../lib/format'

/** OpenAccountButton opens an account for an active customer, at the branch. */
export function OpenAccountButton({ customer }: { customer: Customer }) {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [form] = Form.useForm<{ product_id: string }>()
  const products = useQuery({ queryKey: ['products'], queryFn: api.products, enabled: open, staleTime: 5 * 60_000 })

  const create = useMutation({
    mutationFn: (productId: string) => api.openAccount(customer.id, productId),
    onSuccess: (a) => {
      setOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['accounts', customer.id] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
      modal.success({
        title: 'Account opened',
        content: (
          <>
            {a.product.name} for {fullName(customer)}. Account number:
            <Typography.Title level={3} copyable style={{ margin: '8px 0 0' }}>
              {a.account_number}
            </Typography.Title>
          </>
        ),
      })
    },
    onError: (err) => message.error(errorMessage(err)),
  })

  return (
    <>
      <Button type="primary" icon={<PlusOutlined />} disabled={customer.status !== 'active'} onClick={() => { form.resetFields(); setOpen(true) }}>
        Open account
      </Button>
      <Modal
        open={open}
        title={`Open an account for ${fullName(customer)}`}
        okText="Open account"
        okButtonProps={{ loading: create.isPending }}
        onOk={() => form.submit()}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        <Form form={form} layout="vertical" onFinish={(v) => create.mutate(v.product_id)} preserve={false}>
          <Form.Item name="product_id" label="Product" rules={[{ required: true, message: 'Choose a product' }]}>
            <Radio.Group style={{ width: '100%' }}>
              <Space direction="vertical" style={{ width: '100%' }}>
                {products.isLoading && <Typography.Text type="secondary">Loading products…</Typography.Text>}
                {products.data?.map((p) => (
                  <Radio key={p.id} value={p.id}>
                    <Typography.Text strong>{p.name}</Typography.Text>{' '}
                    <Typography.Text type="secondary">
                      {p.currency} · {p.type} · minimum balance {formatMoney(p.min_balance, p.currency)}
                      {p.interest_rate_bps > 0 && ` · ${(p.interest_rate_bps / 100).toFixed(2)}% interest`}
                    </Typography.Text>
                  </Radio>
                ))}
              </Space>
            </Radio.Group>
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
