import type { FormInstance } from 'antd'
import { ApiError } from '../api/client'

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error) return err.message
  return 'Something went wrong'
}

/**
 * applyFieldErrors puts the API's per-field problems beside the form's
 * fields, and says whether there were any. Field names are the API's.
 */
export function applyFieldErrors(form: FormInstance, err: unknown, rename: Record<string, string> = {}): boolean {
  if (!(err instanceof ApiError) || Object.keys(err.fields).length === 0) return false
  const known = new Set(Object.keys(form.getFieldsValue(true)))
  const fields = Object.entries(err.fields)
    .map(([name, problem]) => ({ name: rename[name] ?? name, errors: [problem] }))
    .filter((f) => known.has(f.name))
  form.setFields(fields)
  return fields.length > 0
}
