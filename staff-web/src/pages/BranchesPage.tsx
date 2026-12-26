import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { api } from '../api'
import type { Branch } from '../api/types'
import { DataTable } from '../components/DataTable'
import { Field, FormDialog } from '../components/forms'
import { ErrorAlert, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { errorMessage, setServerErrors } from '../lib/errors'
import { fieldProps } from '../lib/forms'
import { useBranches } from '../lib/hooks'
import { notify } from '../lib/notify'

interface Values {
  code: string
  name: string
  region: string
  district: string
  address: string
  phone: string
  status: string
}

const names = ['code', 'name', 'region', 'district', 'address', 'phone', 'status'] as const

function BranchForm({ editing, onClose }: { editing: Branch | 'new'; onClose: () => void }) {
  const queryClient = useQueryClient()
  const isNew = editing === 'new'
  const { control, register, handleSubmit, setError, formState } = useForm<Values>({
    defaultValues: isNew
      ? { code: '', name: '', region: '', district: '', address: '', phone: '', status: 'open' }
      : {
          code: editing.code,
          name: editing.name,
          region: editing.region ?? '',
          district: editing.district ?? '',
          address: editing.address ?? '',
          phone: editing.phone ?? '',
          status: editing.status,
        },
  })
  const errors = formState.errors
  const save = useMutation({
    mutationFn: ({ code, status, ...details }: Values) =>
      isNew ? api.createBranch({ code: code.trim().toUpperCase(), ...details }) : api.updateBranch(editing.id, { ...details, status }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['branches'] })
      notify.success('Saved')
      onClose()
    },
    onError: (err) => !setServerErrors(setError, names, err) && notify.error(errorMessage(err)),
  })
  const text = (name: 'region' | 'district' | 'address' | 'phone', label: string, hint?: string) => (
    <Field id={`branch-${name}`} label={label} hint={hint} error={errors[name]?.message}>
      <Input {...fieldProps(`branch-${name}`, errors[name]?.message)} {...register(name)} />
    </Field>
  )
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={isNew ? 'New branch' : `Edit ${editing.name}`}
      okText={isNew ? 'Create' : 'Save'}
      busy={save.isPending}
      onSubmit={handleSubmit((v) => save.mutate(v))}
    >
      <Field id="branch-code" label="Code" error={errors.code?.message}>
        <Input
          disabled={!isNew}
          className="uppercase"
          {...fieldProps('branch-code', errors.code?.message)}
          {...register('code', { validate: (v) => !isNew || /^[A-Za-z0-9]{2,10}$/.test(v.trim()) || '2 to 10 letters or digits' })}
        />
      </Field>
      <Field id="branch-name" label="Name" error={errors.name?.message}>
        <Input {...fieldProps('branch-name', errors.name?.message)} {...register('name', { validate: (v) => v.trim() !== '' || 'Enter a name' })} />
      </Field>
      {text('region', 'Region')}
      {text('district', 'District')}
      {text('address', 'Address')}
      {text('phone', 'Phone', '+255… or 0…')}
      {!isNew && (
        <Controller
          control={control}
          name="status"
          render={({ field }) => (
            <Field id="branch-status" label="Status">
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id="branch-status" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="open">Open</SelectItem>
                  <SelectItem value="closed">Closed</SelectItem>
                </SelectContent>
              </Select>
            </Field>
          )}
        />
      )}
    </FormDialog>
  )
}

export function BranchesPage() {
  const { data, isLoading, error } = useBranches()
  const [editing, setEditing] = useState<Branch | 'new' | null>(null)
  return (
    <>
      <PageHeader
        title="Branches"
        extra={
          <Button onClick={() => setEditing('new')}>
            <Plus aria-hidden="true" /> New branch
          </Button>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<Branch>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          columns={[
            { title: 'Code', render: (b) => <span className="font-semibold">{b.code}</span> },
            { title: 'Name', dataIndex: 'name' },
            { title: 'Region', dataIndex: 'region' },
            { title: 'District', dataIndex: 'district' },
            { title: 'Address', wrap: true, dataIndex: 'address' },
            { title: 'Phone', dataIndex: 'phone' },
            { title: 'Status', render: (b) => <StatusTag value={b.status} /> },
            {
              title: '',
              align: 'right',
              render: (b) => (
                <Button size="sm" variant="outline" onClick={() => setEditing(b)}>
                  Edit
                </Button>
              ),
            },
          ]}
        />
      </Panel>
      {editing && <BranchForm editing={editing} onClose={() => setEditing(null)} />}
    </>
  )
}
