import { App, Button, Form, Input, Modal, type ButtonProps } from 'antd'
import { useState, type ReactNode } from 'react'
import { errorMessage } from '../lib/errors'

/** ReasonButton asks for a reason in a dialog, then does something with it. */
export function ReasonButton({
  label,
  title,
  okText,
  danger,
  required = true,
  onConfirm,
  buttonProps,
  description,
}: {
  label: ReactNode
  title: string
  okText?: string
  danger?: boolean
  required?: boolean
  onConfirm: (reason: string) => Promise<unknown>
  buttonProps?: ButtonProps
  description?: ReactNode
}) {
  const { message } = App.useApp()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [form] = Form.useForm<{ reason: string }>()

  const submit = async ({ reason }: { reason: string }) => {
    setBusy(true)
    try {
      await onConfirm((reason ?? '').trim())
      setOpen(false)
    } catch (err) {
      message.error(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Button danger={danger} {...buttonProps} onClick={() => { form.resetFields(); setOpen(true) }}>
        {label}
      </Button>
      <Modal
        open={open}
        title={title}
        okText={okText ?? title}
        okButtonProps={{ danger, loading: busy }}
        onOk={() => form.submit()}
        onCancel={() => setOpen(false)}
        destroyOnHidden
      >
        {description}
        <Form form={form} layout="vertical" onFinish={submit} preserve={false}>
          <Form.Item
            name="reason"
            label="Reason"
            rules={required ? [{ required: true, whitespace: true, message: 'Give a reason' }] : []}
          >
            <Input.TextArea rows={3} maxLength={1000} autoFocus />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
