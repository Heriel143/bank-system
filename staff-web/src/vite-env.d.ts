/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** The gateway's address. Empty: the page's own origin, through Vite's proxy. */
  readonly VITE_API_URL?: string
}
