import { PlusOutlined } from '@ant-design/icons'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Alert, App, Button, Card, Form, Input, Modal, Select, Table } from 'antd'
import { useState } from 'react'
import { api } from '../api'
import type { Branch } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { applyFieldErrors, errorMessage } from '../lib/errors'
import { useBranches } from '../lib/hooks'

interface Values {
  code: string
  name: string
  region: string
  district: string
  address: string
  phone: string
  status: string
}

function BranchForm({ editing, onClose }: { editing: Branch | 'new'; onClose: () => void }) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [form] = Form.useForm<Values>()
  const isNew = editing === 'new'
  const save = useMutation({
    mutationFn: ({ code, status, ...details }: Values) =>
      isNew ? api.createBranch({ code: code.trim().toUpperCase(), ...details }) : api.updateBranch(editing.id, { ...details, status }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['branches'] })
      message.success('Saved')
      onClose()
    },
    onError: (err) => !applyFieldErrors(form, err) && message.error(errorMessage(err)),
  })
  return (
    <Modal open title={isNew ? 'New branch' : `Edit ${editing.name}`} okText={isNew ? 'Create' : 'Save'}
      okButtonProps={{ loading: save.isPending }} onOk={() => form.submit()} onCancel={onClose} destroyOnHidden>
      <Form<Values>
        form={form}
        layout="vertical"
        onFinish={(v) => save.mutate(v)}
        initialValues={
          isNew
            ? { code: '', name: '', region: '', district: '', address: '', phone: '', status: 'open' }
            : { ...editing }
        }
      >
        <Form.Item name="code" label="Code" rules={[{ required: true, pattern: /^[A-Za-z0-9]{2,10}$/, message: '2 to 10 letters or digits' }]}>
          <Input disabled={!isNew} style={{ textTransform: 'uppercase' }} />
        </Form.Item>
        <Form.Item name="name" label="Name" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item>
        <Form.Item name="region" label="Region"><Input /></Form.Item>
        <Form.Item name="district" label="District"><Input /></Form.Item>
        <Form.Item name="address" label="Address"><Input /></Form.Item>
        <Form.Item name="phone" label="Phone" extra="+255… or 0…"><Input /></Form.Item>
        {!isNew && (
          <Form.Item name="status" label="Status">
            <Select options={[{ value: 'open', label: 'Open' }, { value: 'closed', label: 'Closed' }]} />
          </Form.Item>
        )}
      </Form>
    </Modal>
  )
}

export function BranchesPage() {
  const { data, isLoading, error } = useBranches()
  const [editing, setEditing] = useState<Branch | 'new' | null>(null)
  return (
    <>
      <PageHeader title="Branches" extra={<Button type="primary" icon={<PlusOutlined />} onClick={() => setEditing('new')}>New branch</Button>} />
      {error && <Alert type="error" showIcon title={errorMessage(error)} style={{ marginBottom: 16 }} />}
      <Card>
        <Table<Branch>
          rowKey="id"
          loading={isLoading}
          dataSource={data ?? []}
          pagination={false}
          columns={[
            { title: 'Code', dataIndex: 'code' },
            { title: 'Name', dataIndex: 'name' },
            { title: 'Region', dataIndex: 'region' },
            { title: 'District', dataIndex: 'district' },
            { title: 'Address', dataIndex: 'address' },
            { title: 'Phone', dataIndex: 'phone' },
            { title: 'Status', render: (_, b) => <StatusTag value={b.status} /> },
            { title: '', align: 'right', render: (_, b) => <Button size="small" onClick={() => setEditing(b)}>Edit</Button> },
          ]}
        />
      </Card>
      {editing && <BranchForm editing={editing} onClose={() => setEditing(null)} />}
    </>
  )
}
