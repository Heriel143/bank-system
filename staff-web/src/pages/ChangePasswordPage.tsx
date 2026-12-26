import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, useLocation, useNavigate } from 'react-router'
import { client } from '../api'
import { useAuth } from '../auth/context'
import { Field } from '../components/forms'
import { LoadingButton, Note } from '../components/kit'
import { Input } from '../components/ui/input'
import { errorMessage, setServerErrors } from '../lib/errors'
import { fieldProps } from '../lib/forms'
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
  const [error, setError] = useState<string | null>(null)
  const { register, handleSubmit, setError: setFieldError, getValues, formState } = useForm<Values>({
    defaultValues: { email: state.email ?? '', current_password: '', new_password: '', confirm: '' },
  })
  const errors = formState.errors

  const onSubmit = async (v: Values) => {
    setError(null)
    try {
      await client.changePassword(v.email.trim(), v.current_password, v.new_password)
      await login(v.email.trim(), v.new_password)
      navigate(state.from ?? '/', { replace: true })
    } catch (err) {
      if (!setServerErrors(setFieldError, ['email', 'current_password', 'new_password', 'confirm'] as const, err)) {
        setError(errorMessage(err))
      }
    }
  }

  return (
    <AuthShell title="Choose a new password">
      <form noValidate onSubmit={handleSubmit(onSubmit)} className="grid gap-4">
        <p className="m-0 text-muted-foreground">You signed in with a temporary password. Choose your own to continue.</p>
        {error && <Note tone="bad" title={error} />}
        <Field id="cp-email" label="Email" error={errors.email?.message}>
          <Input
            type="email"
            autoComplete="username"
            {...fieldProps('cp-email', errors.email?.message)}
            {...register('email', { validate: (v) => /^\S+@\S+\.\S+$/.test(v.trim()) || 'Enter your work email' })}
          />
        </Field>
        <Field id="cp-current" label="Temporary password" error={errors.current_password?.message}>
          <Input
            type="password"
            autoComplete="current-password"
            autoFocus={!!state.email}
            {...fieldProps('cp-current', errors.current_password?.message)}
            {...register('current_password', { required: 'Enter the temporary password' })}
          />
        </Field>
        <Field
          id="cp-new"
          label="New password"
          hint="At least 12 characters. A few unrelated words make a good one."
          error={errors.new_password?.message}
        >
          <Input
            type="password"
            autoComplete="new-password"
            {...fieldProps('cp-new', errors.new_password?.message)}
            {...register('new_password', { minLength: { value: 12, message: 'Use at least 12 characters' }, required: 'Use at least 12 characters' })}
          />
        </Field>
        <Field id="cp-confirm" label="New password, again" error={errors.confirm?.message}>
          <Input
            type="password"
            autoComplete="new-password"
            {...fieldProps('cp-confirm', errors.confirm?.message)}
            {...register('confirm', {
              required: 'Enter the new password again',
              validate: (v) => v === getValues('new_password') || 'The two passwords are different',
            })}
          />
        </Field>
        <LoadingButton type="submit" size="lg" className="w-full" loading={formState.isSubmitting}>
          Change password and sign in
        </LoadingButton>
        <div className="text-center">
          <Link to="/login">Back to sign in</Link>
        </div>
      </form>
    </AuthShell>
  )
}
