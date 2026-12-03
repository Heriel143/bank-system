import { CheckOutlined, CloseOutlined, QuestionOutlined } from '@ant-design/icons'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { App, Button, Form, Input, Modal, Radio, Space } from 'antd'
import { useState } from 'react'
import { api, type KycAction, type RiskRating } from '../api'
import type { Customer } from '../api/types'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { fullName } from '../lib/format'

const titles: Record<KycAction, string> = {
  approve: 'Approve',
  reject: 'Reject',
  'request-info': 'Ask for more information',
}

interface Values {
  risk_rating?: RiskRating
  reason?: string
}

/** KycDecision approves a customer with a risk rating, rejects them, or asks for more. */
export function KycDecision({ customer, onDone }: { customer: Customer; onDone?: (c: Customer) => void }) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [action, setAction] = useState<KycAction | null>(null)
  const [form] = Form.useForm<Values>()

  const decide = useMutation({
    mutationFn: (v: Values) =>
      api.decideKyc(customer.id, action!, {
        reason: v.reason?.trim() || undefined,
        risk_rating: action === 'approve' ? v.risk_rating : undefined,
      }),
    onSuccess: (c) => {
      message.success(`${fullName(c)}: ${titles[action!].toLowerCase()} recorded`)
      setAction(null)
      form.resetFields()
      void queryClient.invalidateQueries({ queryKey: ['customers'] })
      void queryClient.invalidateQueries({ queryKey: ['customer', customer.id] })
      void queryClient.invalidateQueries({ queryKey: ['dashboard'] })
      onDone?.(c)
    },
    onError: (err) => {
      if (!applyFieldErrors(form, err)) message.error(errorMessage(err))
    },
  })

  const open = (a: KycAction) => {
    form.resetFields()
    setAction(a)
  }

  return (
    <>
      <Space wrap>
        <Button type="primary" icon={<CheckOutlined />} onClick={() => open('approve')}>
          Approve
        </Button>
        <Button icon={<QuestionOutlined />} onClick={() => open('request-info')}>
          Request info
        </Button>
        <Button danger icon={<CloseOutlined />} onClick={() => open('reject')}>
          Reject
        </Button>
      </Space>
      <Modal
        open={action !== null}
        title={action ? `${titles[action]}: ${fullName(customer)}` : ''}
        okText={action ? titles[action] : 'OK'}
        okButtonProps={{ danger: action === 'reject', loading: decide.isPending }}
        onOk={() => form.submit()}
        onCancel={() => setAction(null)}
        destroyOnHidden
      >
        <Form<Values> form={form} layout="vertical" onFinish={(v) => decide.mutate(v)} preserve={false}>
          {action === 'approve' && (
            <Form.Item name="risk_rating" label="Risk rating" rules={[{ required: true, message: 'Choose a risk rating' }]}>
              <Radio.Group optionType="button" buttonStyle="solid" options={[
                { value: 'low', label: 'Low' },
                { value: 'medium', label: 'Medium' },
                { value: 'high', label: 'High' },
              ]} />
            </Form.Item>
          )}
          <Form.Item
            name="reason"
            label={action === 'approve' ? 'Note (optional)' : 'Reason — the customer reads this'}
            rules={action === 'approve' ? [] : [{ required: true, whitespace: true, message: 'Give a reason' }]}
          >
            <Input.TextArea rows={3} maxLength={1000} showCount />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
