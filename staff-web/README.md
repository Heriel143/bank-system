# Staff portal

The bank's web app for its staff: KYC review, customers and accounts, the
teller's counter and till, approvals, vaults, and staff and branch admin.
Vite, React, TypeScript, React Router and TanStack Query, with shadcn/ui
(Radix and Tailwind CSS) in "Sand", the BOT app's look.

## Run it

Start the backend first (from `backend/`: `docker compose --profile app up -d --build --wait`,
then `make admin` and `make seed-demo`). Then:

```bash
npm install
npm run dev
```

The portal is at http://localhost:5173. In development it calls `/v1` on its
own origin and Vite passes the calls on to the gateway at
`http://localhost:8090` (`GATEWAY_URL` changes that). Set `VITE_API_URL` to
call a gateway directly instead; its `GATEWAY_CORS_ORIGINS` must list the
portal's origin (the default lists 5173 and 5174).

Sign in with the demo staff from `make seed-demo` (`manager.hq@bank.test`,
`teller.hq@bank.test`, `kyc.hq@bank.test`, and the same at `.br2`); their
password is `DEMO_STAFF_PASSWORD` in `backend/.env`.

## How it works

- `src/api/client.ts` talks to the gateway. The access token lives only in
  memory, the refresh token in `sessionStorage`: a reload keeps you signed in,
  closing the tab signs you out. The access token is renewed a minute before
  it expires, and again if a request gets a 401; concurrent requests share one
  refresh, so the rotating refresh token is spent once.
- `src/auth/roles.ts` says which pages and actions each role gets. The backend
  checks roles itself; the portal only hides what would be refused.
- Money is always an integer of minor units. `src/lib/money.ts` formats it
  ("TSh 1,250,000.00", "USD 20.00") and parses what people type without
  floating point.
- The look: `src/index.css` holds the Sand colours as CSS variables (the
  same values as the app's `mobile/lib/theme/tokens.dart`) and the Plus
  Jakarta Sans font. `src/components/ui/` are shadcn/ui components, copied
  in and changed where the look needs it (pill buttons, white fields).
  `src/components/kit.tsx`, `DataTable.tsx` and `forms.tsx` are the pieces
  every screen is built from; forms use react-hook-form, with the API's
  field errors put beside their fields. `src/theme.ts` holds the bank's name.

## Checks

```bash
npm run lint
npm run typecheck
npm test
npm run build
```
