import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Navigate, useLocation, useNavigate } from 'react-router'
import { ApiError } from '../api/client'
import { useAuth } from '../auth/context'
import { Field } from '../components/forms'
import { LoadingButton, Note } from '../components/kit'
import { Input } from '../components/ui/input'
import { errorMessage } from '../lib/errors'
import { fieldProps } from '../lib/forms'
import { AuthShell } from './AuthShell'

interface Values {
  email: string
  password: string
}

export function LoginPage() {
  const { status, login } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()
  const from = (location.state as { from?: string; notice?: string } | null)?.from ?? '/'
  const notice = (location.state as { notice?: string } | null)?.notice
  const [error, setError] = useState<string | null>(null)
  const { register, handleSubmit, formState } = useForm<Values>({ defaultValues: { email: '', password: '' } })
  const errors = formState.errors

  if (status === 'signedIn') return <Navigate to={from} replace />

  const onSubmit = async ({ email, password }: Values) => {
    setError(null)
    try {
      await login(email.trim(), password)
      navigate(from, { replace: true })
    } catch (err) {
      if (err instanceof ApiError && err.code === 'password_change_required') {
        navigate('/change-password', { state: { email: email.trim(), from } })
        return
      }
      setError(err instanceof ApiError && err.status === 401 ? 'Wrong email or password.' : errorMessage(err))
    }
  }

  return (
    <AuthShell title="Sign in">
      <form noValidate onSubmit={handleSubmit(onSubmit)} className="grid gap-4">
        {notice && <Note tone="good" title={notice} />}
        {error && <Note tone="bad" title={error} />}
        <Field id="login-email" label="Email" error={errors.email?.message}>
          <Input
            type="email"
            autoComplete="username"
            autoFocus
            className="h-11"
            {...fieldProps('login-email', errors.email?.message)}
            {...register('email', { validate: (v) => /^\S+@\S+\.\S+$/.test(v.trim()) || 'Enter your work email' })}
          />
        </Field>
        <Field id="login-password" label="Password" error={errors.password?.message}>
          <Input
            type="password"
            autoComplete="current-password"
            className="h-11"
            {...fieldProps('login-password', errors.password?.message)}
            {...register('password', { required: 'Enter your password' })}
          />
        </Field>
        <LoadingButton type="submit" size="lg" className="w-full" loading={formState.isSubmitting}>
          Sign in
        </LoadingButton>
      </form>
    </AuthShell>
  )
}
