#!/usr/bin/env bash
# End-to-end check of loans through the gateway. Usage: scripts/e2e-loans.sh .
# Needs make admin and make seed-demo done. Development only: it runs the loan
# jobs as of days to come, which moves every active loan on the stack forward.
set -uo pipefail
cd "$1"
API=http://localhost:8090
DEMO=$(grep '^DEMO_STAFF_PASSWORD=.' .env | tail -1 | cut -d= -f2-)
ADMIN_PW=$(grep '^ADMIN_PASSWORD=' .env | tail -1 | cut -d= -f2-)
PW="correct horse battery staple"
PASS=0; FAIL=0
check() { if [[ "$2" == "$3" ]]; then echo "PASS  $1"; PASS=$((PASS+1)); else echo "FAIL  $1: want $2, got $3"; FAIL=$((FAIL+1)); fi; }
B=$(mktemp); trap 'rm -f "$B"' EXIT
call() { # METHOD PATH TOKEN [JSON] [KEY] -> status
  local a=(-s -o $B -w '%{http_code}' -X "$1" "$API$2" -H 'Content-Type: application/json')
  [[ -n "$3" ]] && a+=(-H "Authorization: Bearer $3"); [[ $# -ge 4 && -n "$4" ]] && a+=(-d "$4")
  [[ $# -ge 5 ]] && a+=(-H "Idempotency-Key: $5")
  local s; for _ in $(seq 1 20); do s=$(curl "${a[@]}"); [[ $s != 429 ]] && break; sleep 4; done; echo "$s"
}
body() { jq -r "$1" $B; }
customer() { call POST /v1/auth/login "" "{\"email\":\"$1\",\"password\":\"$PW\"}" >/dev/null; body .access_token; }
staff() { call POST /v1/staff/auth/login "" "{\"email\":\"$1\",\"password\":\"$2\"}" >/dev/null; body .access_token; }
ADMIN=$(staff admin@bank.test "$ADMIN_PW"); TELLER=$(staff teller.hq@bank.test "$DEMO"); KYC=$(staff kyc.hq@bank.test "$DEMO")
OFFICER=$(staff loans.hq@bank.test "$DEMO"); MANAGER=$(staff manager.hq@bank.test "$DEMO")
collect() { call POST /v1/staff/jobs/loan-collections/run "$ADMIN" "{\"as_of\":\"$1T06:00:00+03:00\"}" >/dev/null; }

# onboard: a new customer at HQ, KYC approved, a savings account with SHILLINGS in it.
# Sets TOKEN, ACCT, EMAIL.
onboard() {
  local n=$RANDOM$RANDOM; EMAIL="p4e2e$n@example.com"
  call POST /v1/auth/register "" "{\"email\":\"$EMAIL\",\"password\":\"$PW\"}" >/dev/null
  TOKEN=$(customer "$EMAIL")
  call POST /v1/customers/me "$TOKEN" "{\"first_name\":\"Upendo\",\"last_name\":\"Massawe\",\"date_of_birth\":\"1988-08-08\",\"gender\":\"female\",\"phone\":\"$(printf '+2557%08d' $((n % 100000000)))\",\"nida_number\":\"$(printf '%020d' $n)\",\"region\":\"Dar es Salaam\",\"district\":\"Ilala\",\"street\":\"Samora Avenue\",\"home_branch_id\":\"b7a2c3d4-0001-4a00-8000-000000000001\"}" >/dev/null
  local id; id=$(body .id)
  curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=national_id -F file=@api/samples/national-id.pdf
  curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=selfie -F file=@api/samples/selfie.jpg
  call POST /v1/customers/me/kyc/submit "$TOKEN" >/dev/null
  call POST /v1/staff/customers/$id/kyc/approve "$KYC" '{"risk_rating":"low"}' >/dev/null
  call GET /v1/products "$TOKEN" >/dev/null
  call POST /v1/accounts "$TOKEN" "{\"product_id\":\"$(body '.products[] | select(.code=="SAV-TZS") | .id')\"}" >/dev/null; ACCT=$(body .id)
  call POST /v1/staff/tills "$TELLER" '{"currency":"TZS"}' >/dev/null
  call POST /v1/staff/cash/deposit "$TELLER" "{\"account_id\":\"$ACCT\",\"amount\":$(($1 * 100))}" >/dev/null
}
balance() { call GET /v1/accounts/$ACCT "$TOKEN" >/dev/null; body .balance; }
# borrow CODE SHILLINGS MONTHS: applies, recommended, approved by the manager, disbursed. Sets LOAN.
borrow() {
  call GET /v1/loan-products "$TOKEN" >/dev/null
  local product; product=$(body ".products[] | select(.code==\"$1\") | .id")
  call POST /v1/loans/applications "$TOKEN" "{\"product_id\":\"$product\",\"amount\":$(($2 * 100)),\"term_months\":$3,\"purpose\":\"Stock\",\"monthly_income\":150000000,\"repayment_account_id\":\"$ACCT\"}" >/dev/null
  APP=$(body .id)
  call POST /v1/staff/loan-applications/$APP/recommend "$OFFICER" '{"reason":"Checked"}' >/dev/null
  APPROVE_OWN="$(call POST /v1/staff/loan-applications/$APP/approve "$OFFICER" '{}') $(body .error.code)"
  call POST /v1/staff/loan-applications/$APP/approve "$MANAGER" '{"reason":"Fine"}' >/dev/null
  DISBURSE=$(call POST /v1/staff/loan-applications/$APP/disburse "$OFFICER"); LOAN=$(body .id)
}

# --- A loan collected, month by month, to the end.
onboard 300000; A_TOKEN=$TOKEN; A_ACCT=$ACCT; A_EMAIL=$EMAIL
call GET /v1/loan-products "$TOKEN" >/dev/null; SALARY=$(body '.products[] | select(.code=="LN-SALARY") | .id')
check "quote TSh 1,000,000 over 12 months at 18%" "200 9167999 1000000 99000000" "$(s=$(call GET "/v1/loans/quote?product=$SALARY&amount=100000000&term=12" "$TOKEN"); echo "$s $(body .instalment) $(body .fee) $(body .net_disbursed)")"
borrow LN-SALARY 1000000 12
check "the recommender can't approve" "422 recommender_cannot_approve" "$APPROVE_OWN"
check "disbursed" "201 active" "$DISBURSE $(body .status)"
check "the money, less the 1% fee, in the account" $((30000000 + 99000000)) "$(balance)"
call GET /v1/loans/$LOAN "$TOKEN" >/dev/null
DUES=$(body '[.schedule[].due_date] | join(" ")'); REPAID=$(body '[.schedule[].payment] | add')
for d in $DUES; do collect "$d"; done
call GET /v1/loans/$LOAN "$TOKEN" >/dev/null
check "after twelve collections, closed and owing nothing" "closed 0" "$(body '"\(.status) \(.outstanding)"')"
check "every instalment paid" 12 "$(body '[.schedule[] | select(.status=="paid")] | length')"
check "the account paid the schedule exactly" $((30000000 + 99000000 - REPAID)) "$(balance)"
check "a teller can't see the portfolio" 403 "$(call GET /v1/staff/loans/portfolio "$TELLER")"

# --- A loan left unpaid: arrears, penalties, classification, provisioning, write-off.
onboard 0
borrow LN-EMERGENCY 500000 6
call POST /v1/staff/accounts/$ACCT/freeze "$MANAGER" '{"reason":"Customer absconded"}' >/dev/null
call GET /v1/loans/$LOAN "$TOKEN" >/dev/null; DUE1=$(body '.schedule[0].due_date')
collect "$(date -d "$DUE1 +100 days" +%F)"
call GET /v1/loans/$LOAN "$TOKEN" >/dev/null
check "a hundred days late: substandard" "100 substandard" "$(body '"\(.days_in_arrears) \(.classification)"')"
check "penalties charged after the grace days" true "$(body '[.schedule[].penalty] | add > 0')"
check "a repayment needs a confirm token" 422 "$(call POST /v1/loans/$LOAN/repayments "$TOKEN" '{"amount":100}')"
check "  which it says" confirm_required "$(body .error.code)"
call GET /v1/staff/loans/portfolio "$ADMIN" >/dev/null
check "PAR30 counts it" true "$(body '.par30 > 0 and .par30_bps > 0')"
call POST /v1/staff/jobs/month-end/run "$ADMIN" "{\"as_of\":\"$(TZ=Africa/Dar_es_Salaam date -d "$(TZ=Africa/Dar_es_Salaam date +%Y-%m-01) +1 month" +%Y-%m-01T01:00:00+03:00)\"}" >/dev/null
PROV=$(body .result.provisioning.required); ALREADY=$(body '.result.provisioning.already_done // false')
call GET /v1/staff/loans/portfolio "$ADMIN" >/dev/null
if [[ $ALREADY == true ]]; then
  check "provisioned once a month (done before)" true "$(body '.allowance != null')"
else
  check "month-end sets the allowance to what the book requires" "$PROV" "$(body .allowance)"
fi
collect "$(date -d "$DUE1 +400 days" +%F)"
call GET /v1/loans/$LOAN "$TOKEN" >/dev/null
check "over a year late: loss" loss "$(body .classification)"
check "an officer can't propose a write-off" 403 "$(call POST /v1/staff/loans/$LOAN/write-off "$OFFICER" '{"reason":"Gone"}')"
check "a manager proposes" 200 "$(call POST /v1/staff/loans/$LOAN/write-off "$MANAGER" '{"reason":"Gone, every effort made"}')"
check "an admin confirms" "200 written_off 0" "$(s=$(call POST /v1/staff/loans/$LOAN/write-off/confirm "$ADMIN"); echo "$s $(body .status) $(body .outstanding)")"

# Emails.
sleep 3
S1=$(curl -s "http://localhost:8025/api/v1/search?query=to:$A_EMAIL" | jq -r '[.messages[].Subject] | join(" | ")')
check "applied, approved, disbursed, repaid and paid-off emails" yes "$(for s in 'received your loan application' 'loan is approved' 'from your loan is in your account' 'for your loan' 'loan is paid off'; do echo "$S1" | grep -q "$s" || exit; done; echo yes)"
S2=$(curl -s "http://localhost:8025/api/v1/search?query=to:$EMAIL" | jq -r '[.messages[].Subject] | join(" | ")')
check "overdue and penalty emails" yes "$(echo "$S2" | grep -q "wasn't paid" && echo "$S2" | grep -q 'late penalty' && echo yes)"

# The books: debits = credits in every currency, and the wallet's reconciliation agrees.
check "trial balance" 0 "$(docker compose exec -T postgres psql -U payments -d wallet -tAc "select count(*) from (select currency from entries group by currency having sum(case direction when 'debit' then amount else -amount end) <> 0) x")"
check "interest and penalty income earned" t "$(docker compose exec -T postgres psql -U payments -d wallet -tAc "select bool_and(b > 0) from (select sum(case e.direction when 'credit' then e.amount else -e.amount end) b from entries e join accounts a on a.id=e.account_id where a.name in ('interest_income','penalty_income') group by a.name) x")"
check "loan postings all posted" 0 "$(docker compose exec -T postgres psql -U payments -d core -tAc "select count(*) from loan_postings where status <> 'posted'")"
for _ in $(seq 1 30); do
  LAST=$(docker compose exec -T postgres psql -U payments -d wallet -tAc "select status || ' ' || coalesce(jsonb_array_length(summary->'discrepancies'),0) from job_runs where job='reconcile' and started_at > now() - interval '20 seconds' order by id desc limit 1")
  [[ -n "$LAST" ]] && break; sleep 2
done
check "reconciliation" "succeeded 0" "$LAST"

echo "$PASS passed, $FAIL failed"

[[ $FAIL == 0 ]]
