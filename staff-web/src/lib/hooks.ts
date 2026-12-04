import { useQuery } from '@tanstack/react-query'
import { api } from '../api'

/** useBranches is every branch, and a way to name one by its ID. */
export function useBranches() {
  const query = useQuery({ queryKey: ['branches'], queryFn: api.branches, staleTime: 5 * 60_000 })
  const branchName = (id?: string | null): string => {
    if (!id) return 'Head office'
    return query.data?.find((b) => b.id === id)?.name ?? '…'
  }
  return { ...query, branchName }
}

/** useStaffNames names a member of staff by their ID. */
export function useStaffNames() {
  const query = useQuery({ queryKey: ['directory'], queryFn: api.directory, staleTime: 5 * 60_000 })
  const staffName = (id?: string | null): string => {
    if (!id) return '—'
    return query.data?.find((s) => s.id === id)?.full_name ?? '…'
  }
  return { ...query, staffName }
}
