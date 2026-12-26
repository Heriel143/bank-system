import { KeyOutlined, PlusOutlined } from '@ant-design/icons'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Form, Input, Modal, Popconfirm, Select, Space, Table, Tag, Typography } from 'antd'
import { useState } from 'react'
import { api } from '../api'
import { allRoles, type Role, type Staff } from '../api/types'
import { useMe } from '../auth/context'
import { roleLabels } from '../auth/roles'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { formatDate } from '../lib/format'
import { useBranches } from '../lib/hooks'

const HEAD_OFFICE = 'head-office'

interface Values {
  email: string
  full_name: string
  roles: Role[]
  branch: string
  status: string
}

/** The temporary password is shown once: the server keeps only its hash. */
function showTemporaryPassword(modal: ReturnType<typeof App.useApp>['modal'], email: string, password: string) {
  modal.success({
    title: 'Temporary password',
    width: 480,
    content: (
      <>
        <Typography.Paragraph>
          Give this to <strong>{email}</strong> in person. It is shown only now, and they must change it when they
          first sign in.
        </Typography.Paragraph>
        <Typography.Paragraph code copyable style={{ fontSize: 18 }}>
          {password}
        </Typography.Paragraph>
      </>
    ),
  })
}

function StaffForm({ editing, onClose }: { editing: Staff | 'new'; onClose: () => void }) {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const branches = useBranches()
  const [form] = Form.useForm<Values>()
  const isNew = editing === 'new'

  const save = useMutation({
    mutationFn: async (v: Values) => {
      const branch_id = v.branch === HEAD_OFFICE ? null : v.branch
      if (isNew) {
        const r = await api.createStaff({ email: v.email.trim(), full_name: v.full_name.trim(), roles: v.roles, branch_id })
        return { email: r.staff.email, temporary: r.temporary_password }
      }
      const s = await api.updateStaff(editing.id, { roles: v.roles, branch_id, status: v.status })
      return { email: s.email, temporary: null }
    },
    onSuccess: ({ email, temporary }) => {
      void queryClient.invalidateQueries({ queryKey: ['staff'] })
      onClose()
      if (temporary) showTemporaryPassword(modal, email, temporary)
      else message.success('Saved')
    },
    onError: (err) => !applyFieldErrors(form, err, { branch_id: 'branch' }) && message.error(errorMessage(err)),
  })

  return (
    <Modal
      open
      title={isNew ? 'New member of staff' : `Edit ${editing.full_name}`}
      okText={isNew ? 'Create' : 'Save'}
      okButtonProps={{ loading: save.isPending }}
      onOk={() => form.submit()}
      onCancel={onClose}
      destroyOnHidden
    >
      <Form<Values>
        form={form}
        layout="vertical"
        onFinish={(v) => save.mutate(v)}
        initialValues={
          isNew
            ? { email: '', full_name: '', roles: [], branch: HEAD_OFFICE, status: 'active' }
            : { email: editing.email, full_name: editing.full_name, roles: editing.roles, branch: editing.branch_id ?? HEAD_OFFICE, status: editing.status }
        }
      >
        <Form.Item name="email" label="Email" rules={[{ required: true, type: 'email' }]}>
          <Input disabled={!isNew} />
        </Form.Item>
        <Form.Item name="full_name" label="Full name" rules={[{ required: true, whitespace: true }]}>
          <Input disabled={!isNew} />
        </Form.Item>
        <Form.Item name="roles" label="Roles" rules={[{ required: true, message: 'Give at least one role' }]}>
          <Select mode="multiple" options={allRoles.map((r) => ({ value: r, label: roleLabels[r] }))} />
        </Form.Item>
        <Form.Item name="branch" label="Branch" extra="Head office staff see every branch.">
          <Select
            options={[
              { value: HEAD_OFFICE, label: 'Head office' },
              ...(branches.data ?? []).map((b) => ({ value: b.id, label: `${b.name} (${b.code})` })),
            ]}
          />
        </Form.Item>
        {!isNew && (
          <Form.Item name="status" label="Status">
            <Select options={[{ value: 'active', label: 'Active' }, { value: 'disabled', label: 'Disabled' }]} />
          </Form.Item>
        )}
      </Form>
    </Modal>
  )
}

export function StaffPage() {
  const me = useMe()
  const { message, modal } = App.useApp()
  const { branchName } = useBranches()
  const [editing, setEditing] = useState<Staff | 'new' | null>(null)
  const { data, isLoading, error } = useQuery({ queryKey: ['staff'], queryFn: api.staff })
  const reset = useMutation({
    mutationFn: (s: Staff) => api.resetStaffPassword(s.id).then((r) => ({ s, r })),
    onSuccess: ({ s, r }) => showTemporaryPassword(modal, s.email, r.temporary_password),
    onError: (err) => message.error(errorMessage(err)),
  })

  return (
    <>
      <PageHeader
        title="Staff"
        subtitle="Everyone who can sign in to the portal"
        extra={<Button type="primary" icon={<PlusOutlined />} onClick={() => setEditing('new')}>New member of staff</Button>}
      />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<Staff>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={{ pageSize: 25, hideOnSinglePage: true }}
          columns={[
            { title: 'Name', render: (_, s) => <><Typography.Text strong>{s.full_name}</Typography.Text><br /><Typography.Text type="secondary">{s.email}</Typography.Text></> },
            { title: 'Roles', render: (_, s) => s.roles.map((r) => <Tag key={r} color="green">{roleLabels[r]}</Tag>) },
            { title: 'Branch', render: (_, s) => branchName(s.branch_id) },
            {
              title: 'Status',
              render: (_, s) => (
                <Space size={4}>
                  <StatusTag value={s.status} />
                  {s.must_change_password && <Tag color="gold">Temporary password</Tag>}
                </Space>
              ),
            },
            { title: 'Since', render: (_, s) => formatDate(s.created_at) },
            {
              title: '',
              align: 'right',
              render: (_, s) => (
                <Space>
                  <Button size="small" onClick={() => setEditing(s)} disabled={s.id === me.id}>Edit</Button>
                  <Popconfirm
                    title={`Give ${s.full_name} a new temporary password?`}
                    description="Their current password stops working."
                    okText="Reset"
                    onConfirm={() => reset.mutateAsync(s).catch(() => undefined)}
                  >
                    <Button size="small" icon={<KeyOutlined />} disabled={s.id === me.id}>Reset password</Button>
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      </Card>
      {editing && <StaffForm editing={editing} onClose={() => setEditing(null)} />}
    </>
  )
}
