import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Plus } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { api } from '../api'
import { allRoles, type Role, type Staff } from '../api/types'
import { useMe } from '../auth/context'
import { roleLabels } from '../auth/roles'
import { DataTable } from '../components/DataTable'
import { Field, FormDialog } from '../components/forms'
import { ConfirmButton, CopyText, ErrorAlert, Panel } from '../components/kit'
import { PageHeader } from '../components/PageHeader'
import { Pill, StatusTag } from '../components/StatusTag'
import { Button } from '../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '../components/ui/dialog'
import { Input } from '../components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select'
import { errorMessage, setServerErrors } from '../lib/errors'
import { formatDate } from '../lib/format'
import { fieldProps } from '../lib/forms'
import { useBranches } from '../lib/hooks'
import { notify } from '../lib/notify'

const HEAD_OFFICE = 'head-office'

interface Values {
  email: string
  full_name: string
  roles: Role[]
  branch: string
  status: string
}

interface Temporary {
  email: string
  password: string
}

/** The temporary password is shown once: the server keeps only its hash. */
function TemporaryPassword({ shown, onClose }: { shown: Temporary | null; onClose: () => void }) {
  return (
    <Dialog open={shown !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="rounded-lg">
        <DialogHeader>
          <DialogTitle>Temporary password</DialogTitle>
          <DialogDescription>
            Give this to <strong>{shown?.email}</strong> in person. It is shown only now, and they must change it when they first sign
            in.
          </DialogDescription>
        </DialogHeader>
        {shown && <CopyText text={shown.password} className="rounded-md bg-muted px-3 py-2 font-mono text-lg" />}
        <DialogFooter>
          <Button onClick={onClose}>Done</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function StaffForm({ editing, onClose, onTemporary }: { editing: Staff | 'new'; onClose: () => void; onTemporary: (t: Temporary) => void }) {
  const queryClient = useQueryClient()
  const branches = useBranches()
  const isNew = editing === 'new'
  const { control, register, handleSubmit, setError, formState } = useForm<Values>({
    defaultValues: isNew
      ? { email: '', full_name: '', roles: [], branch: HEAD_OFFICE, status: 'active' }
      : { email: editing.email, full_name: editing.full_name, roles: editing.roles, branch: editing.branch_id ?? HEAD_OFFICE, status: editing.status },
  })
  const errors = formState.errors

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
      if (temporary) onTemporary({ email, password: temporary })
      else notify.success('Saved')
    },
    onError: (err) =>
      !setServerErrors(setError, ['email', 'full_name', 'roles', 'branch', 'status'] as const, err, { branch_id: 'branch' }) &&
      notify.error(errorMessage(err)),
  })

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={isNew ? 'New member of staff' : `Edit ${editing.full_name}`}
      okText={isNew ? 'Create' : 'Save'}
      busy={save.isPending}
      onSubmit={handleSubmit((v) => save.mutate(v))}
    >
      <Field id="staff-email" label="Email" error={errors.email?.message}>
        <Input
          type="email"
          disabled={!isNew}
          {...fieldProps('staff-email', errors.email?.message)}
          {...register('email', { validate: (v) => !isNew || /^\S+@\S+\.\S+$/.test(v.trim()) || 'Enter an email address' })}
        />
      </Field>
      <Field id="staff-name" label="Full name" error={errors.full_name?.message}>
        <Input
          disabled={!isNew}
          {...fieldProps('staff-name', errors.full_name?.message)}
          {...register('full_name', { validate: (v) => !isNew || v.trim() !== '' || 'Enter their full name' })}
        />
      </Field>
      <Controller
        control={control}
        name="roles"
        rules={{ validate: (v) => v.length > 0 || 'Give at least one role' }}
        render={({ field, fieldState }) => (
          <fieldset className="m-0 grid gap-1.5 border-0 p-0" aria-describedby={fieldState.error ? 'staff-roles-error' : undefined}>
            <legend className="mb-1.5 text-[13px] font-semibold">Roles</legend>
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
              {allRoles.map((r) => (
                <label key={r} className="flex cursor-pointer items-center gap-2 rounded-md border bg-card px-3 py-2 text-sm hover:bg-muted">
                  <input
                    type="checkbox"
                    className="size-4 accent-[#181512]"
                    checked={field.value.includes(r)}
                    onChange={(e) => field.onChange(e.target.checked ? [...field.value, r] : field.value.filter((x) => x !== r))}
                  />
                  {roleLabels[r]}
                </label>
              ))}
            </div>
            {fieldState.error && (
              <p id="staff-roles-error" role="alert" className="m-0 text-xs font-medium text-destructive">
                {fieldState.error.message}
              </p>
            )}
          </fieldset>
        )}
      />
      <Controller
        control={control}
        name="branch"
        render={({ field, fieldState }) => (
          <Field id="staff-branch" label="Branch" hint="Head office staff see every branch." error={fieldState.error?.message}>
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger id="staff-branch" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={HEAD_OFFICE}>Head office</SelectItem>
                {(branches.data ?? []).map((b) => (
                  <SelectItem key={b.id} value={b.id}>{`${b.name} (${b.code})`}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        )}
      />
      {!isNew && (
        <Controller
          control={control}
          name="status"
          render={({ field }) => (
            <Field id="staff-status" label="Status">
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id="staff-status" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="active">Active</SelectItem>
                  <SelectItem value="disabled">Disabled</SelectItem>
                </SelectContent>
              </Select>
            </Field>
          )}
        />
      )}
    </FormDialog>
  )
}

export function StaffPage() {
  const me = useMe()
  const { branchName } = useBranches()
  const [editing, setEditing] = useState<Staff | 'new' | null>(null)
  const [temporary, setTemporary] = useState<Temporary | null>(null)
  const { data, isLoading, error } = useQuery({ queryKey: ['staff'], queryFn: api.staff })
  const reset = useMutation({
    mutationFn: (s: Staff) => api.resetStaffPassword(s.id).then((r) => ({ s, r })),
    onSuccess: ({ s, r }) => setTemporary({ email: s.email, password: r.temporary_password }),
    onError: (err) => notify.error(errorMessage(err)),
  })

  return (
    <>
      <PageHeader
        title="Staff"
        subtitle="Everyone who can sign in to the portal"
        extra={
          <Button onClick={() => setEditing('new')}>
            <Plus aria-hidden="true" /> New member of staff
          </Button>
        }
      />
      <ErrorAlert error={error} className="mb-4" />
      <Panel>
        <DataTable<Staff>
          rowKey="id"
          loading={isLoading}
          rows={data ?? []}
          pageSize={25}
          columns={[
            {
              title: 'Name',
              render: (s) => (
                <>
                  <div className="font-semibold">{s.full_name}</div>
                  <div className="text-xs text-muted-foreground">{s.email}</div>
                </>
              ),
            },
            {
              title: 'Roles',
              wrap: true,
              render: (s) => (
                <span className="flex flex-wrap gap-1">
                  {s.roles.map((r) => (
                    <Pill key={r} tone="neutral">{roleLabels[r]}</Pill>
                  ))}
                </span>
              ),
            },
            { title: 'Branch', render: (s) => branchName(s.branch_id) },
            {
              title: 'Status',
              render: (s) => (
                <span className="flex flex-wrap gap-1">
                  <StatusTag value={s.status} />
                  {s.must_change_password && <Pill tone="wait">Temporary password</Pill>}
                </span>
              ),
            },
            { title: 'Since', render: (s) => formatDate(s.created_at) },
            {
              title: '',
              align: 'right',
              render: (s) => (
                <div className="flex justify-end gap-2">
                  <Button size="sm" variant="outline" onClick={() => setEditing(s)} disabled={s.id === me.id}>
                    Edit
                  </Button>
                  <ConfirmButton
                    size="sm"
                    variant="outline"
                    title={`Give ${s.full_name} a new temporary password?`}
                    description="Their current password stops working."
                    confirmLabel="Reset"
                    disabled={s.id === me.id}
                    loading={reset.isPending && reset.variables?.id === s.id}
                    onConfirm={() => reset.mutateAsync(s).catch(() => undefined)}
                  >
                    <KeyRound aria-hidden="true" /> Reset password
                  </ConfirmButton>
                </div>
              ),
            },
          ]}
        />
      </Panel>
      {editing && <StaffForm editing={editing} onClose={() => setEditing(null)} onTemporary={setTemporary} />}
      <TemporaryPassword shown={temporary} onClose={() => setTemporary(null)} />
    </>
  )
}
