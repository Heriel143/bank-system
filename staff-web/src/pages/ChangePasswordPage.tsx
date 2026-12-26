import { Alert, Button, Form, Input, Typography } from 'antd'
import { useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { client } from '../api'
import { useAuth } from '../auth/context'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { AuthShell } from './AuthShell'

interface Values {
  email: string
  current_password: string
  new_password: string
  confirm: string
}

/** A temporary password must be changed before it can sign in. */
export function ChangePasswordPage() {
  const { login } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const state = (location.state as { email?: string; from?: string } | null) ?? {}
  const [form] = Form.useForm<Values>()
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const onFinish = async (v: Values) => {
    setBusy(true)
    setError(null)
    try {
      await client.changePassword(v.email.trim(), v.current_password, v.new_password)
      await login(v.email.trim(), v.new_password)
      navigate(state.from ?? '/', { replace: true })
    } catch (err) {
      if (!applyFieldErrors(form, err)) setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthShell title="Choose a new password">
      <Typography.Paragraph type="secondary">
        You signed in with a temporary password. Choose your own to continue.
      </Typography.Paragraph>
      {error && <Alert type="error" showIcon title={error} style={{ marginBottom: 16 }} />}
      <Form<Values> form={form} layout="vertical" onFinish={onFinish} initialValues={{ email: state.email ?? '' }} requiredMark={false}>
        <Form.Item name="email" label="Email" rules={[{ required: true, type: 'email' }]}>
          <Input autoComplete="username" />
        </Form.Item>
        <Form.Item name="current_password" label="Temporary password" rules={[{ required: true }]}>
          <Input.Password autoComplete="current-password" autoFocus={!!state.email} />
        </Form.Item>
        <Form.Item
          name="new_password"
          label="New password"
          rules={[{ required: true, min: 12, message: 'Use at least 12 characters' }]}
          extra="At least 12 characters. A few unrelated words make a good one."
        >
          <Input.Password autoComplete="new-password" />
        </Form.Item>
        <Form.Item
          name="confirm"
          label="New password, again"
          dependencies={['new_password']}
          rules={[
            { required: true },
            ({ getFieldValue }) => ({
              validator: (_, value) =>
                !value || value === getFieldValue('new_password')
                  ? Promise.resolve()
                  : Promise.reject(new Error('The two passwords are different')),
            }),
          ]}
        >
          <Input.Password autoComplete="new-password" />
        </Form.Item>
        <Button type="primary" htmlType="submit" block loading={busy}>
          Change password and sign in
        </Button>
        <div style={{ textAlign: 'center', marginTop: 12 }}>
          <Link to="/login">Back to sign in</Link>
        </div>
      </Form>
    </AuthShell>
  )
}
