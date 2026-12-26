import { toast } from 'sonner'

/** notify tells staff something happened, briefly, at the top of the page. */
export const notify = {
  success: (text: string) => toast.success(text),
  error: (text: string) => toast.error(text),
  info: (text: string) => toast(text),
}
