#!/usr/bin/env bash
# This month's interest and fees, now, for the demo: the core's jobs, run as
# of 00:30 on the 1st of next month in Dar es Salaam. Interest accrues on
# today's balances for the rest of the month; month-end then pays it, with
# 10% tax withheld, and charges the monthly fees. Development only: the core
# refuses to run jobs as of another day anywhere else.
set -euo pipefail
cd "$(dirname "$0")/.."
API=${API:-http://localhost:8090}
env_get() { grep -E "^$1=" .env | tail -1 | cut -d= -f2-; }
EMAIL=$(env_get ADMIN_EMAIL); PASSWORD=$(env_get ADMIN_PASSWORD)
TOKEN=$(curl -s -X POST "$API/v1/staff/auth/login" -H 'Content-Type: application/json' \
  -d "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" | jq -r .access_token)
[[ -n "$TOKEN" && "$TOKEN" != null ]] || { echo "month-end: can't sign in as $EMAIL" >&2; exit 1; }
# 00:30 on the 1st of next month, in Dar es Salaam (UTC+3, all year).
AS_OF=$(TZ=Africa/Dar_es_Salaam date -d "$(TZ=Africa/Dar_es_Salaam date +%Y-%m-01) +1 month" +%Y-%m-01T00:30:00+03:00)
for job in accrue-interest month-end; do
  echo "$job, as of $AS_OF:"
  curl -s -X POST "$API/v1/staff/jobs/$job/run" -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' -d "{\"as_of\":\"$AS_OF\"}" | jq -c '.result // .error'
done
