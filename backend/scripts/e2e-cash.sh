#!/usr/bin/env bash
# End-to-end check of 5c-2, through the gateway: cardless cash codes paid
# out by an agent on the rails, standing orders run by their job, money
# requests paid and declined, and merchant QR codes.
# Usage: scripts/e2e-cash.sh .   Needs make admin and make seed-demo done.
set -uo pipefail
cd "$1"
API=http://localhost:8090
RAILS=http://localhost:8087
DEMO=$(grep '^DEMO_STAFF_PASSWORD=.' .env | tail -1 | cut -d= -f2-)
ADMIN_PW=$(grep '^ADMIN_PASSWORD=' .env | tail -1 | cut -d= -f2-)
PIN=4826
PASS=0; FAIL=0
check() { if [[ "$2" == "$3" ]]; then echo "PASS  $1"; PASS=$((PASS+1)); else echo "FAIL  $1: want $2, got $3"; FAIL=$((FAIL+1)); fi; }
B=$(mktemp); trap 'rm -f "$B"' EXIT
call() { # METHOD PATH TOKEN [JSON] [KEY] [CONFIRM] -> status
  local a=(-s -o $B -w '%{http_code}' -X "$1" "$API$2" -H 'Content-Type: application/json')
  [[ -n "$3" ]] && a+=(-H "Authorization: Bearer $3"); [[ $# -ge 4 && -n "$4" ]] && a+=(-d "$4")
  [[ $# -ge 5 && -n "$5" ]] && a+=(-H "Idempotency-Key: $5")
  [[ $# -ge 6 && -n "$6" ]] && a+=(-H "X-Confirm-Token: $6")
  local s; for _ in $(seq 1 20); do s=$(curl "${a[@]}"); [[ $s != 429 ]] && break; sleep 4; done; echo "$s"
}
body() { jq -r "$1" $B; }
staff() { call POST /v1/staff/auth/login "" "{\"email\":\"$1\",\"password\":\"$2\"}" >/dev/null; body .access_token; }
ADMIN=$(staff admin@bank.test "$ADMIN_PW"); TELLER=$(staff teller.hq@bank.test "$DEMO"); KYC=$(staff kyc.hq@bank.test "$DEMO")
call POST /v1/staff/tills "$TELLER" '{"currency":"TZS"}' >/dev/null

# customer FIRST LAST TSH: signed up with a PIN, KYC approved, a current
# account holding TSH. Sets TOKEN, DEVICE, ACCT, NUMBER and PHONE.
customer() {
  local n=$RANDOM$RANDOM
  call POST /v1/auth/signup "" "{\"email\":\"cash$n@example.com\",\"pin\":\"$PIN\",\"device_name\":\"Test phone\"}" >/dev/null
  DEVICE=$(body .device_id); TOKEN=$(body .access_token); PHONE=$(printf '+2557%08d' $((n % 100000000)))
  call POST /v1/customers/me "$TOKEN" "{\"first_name\":\"$1\",\"last_name\":\"$2\",\"date_of_birth\":\"1988-08-08\",\"gender\":\"female\",\"phone\":\"$PHONE\",\"nida_number\":\"$(printf '%020d' $n)\",\"region\":\"Dar es Salaam\",\"district\":\"Ilala\",\"street\":\"Samora Avenue\",\"home_branch_id\":\"b7a2c3d4-0001-4a00-8000-000000000001\"}" >/dev/null
  local cust; cust=$(body .id)
  curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=national_id -F file=@api/samples/national-id.pdf
  curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=selfie -F file=@api/samples/selfie.jpg
  call POST /v1/customers/me/kyc/submit "$TOKEN" >/dev/null
  call POST /v1/staff/customers/$cust/kyc/approve "$KYC" '{"risk_rating":"low"}' >/dev/null
  call GET /v1/products "$TOKEN" >/dev/null
  call POST /v1/accounts "$TOKEN" "{\"product_id\":\"$(body '.products[] | select(.code=="CUR-TZS") | .id')\"}" >/dev/null
  ACCT=$(body .id); NUMBER=$(body .account_number)
  [[ $3 -gt 0 ]] && call POST /v1/staff/cash/deposit "$TELLER" "{\"account_id\":\"$ACCT\",\"amount\":$3}" >/dev/null
}
balance() { call GET /v1/accounts/$2 "$1" >/dev/null; body .balance; }
confirm() { call POST /v1/auth/confirm "$1" "{\"device_id\":\"$2\",\"pin\":\"$PIN\"}" >/dev/null; body .confirm_token; }
payout() { curl -s -o $B -w '%{http_code}' -X POST $RAILS/dev/payouts -H 'Content-Type: application/json' -d "{\"agent\":\"AG-001\",\"phone\":\"$1\",\"code\":\"$2\",\"amount\":$3}"; }
run() { call POST /v1/staff/jobs/$1/run "$ADMIN" "{\"as_of\":\"$2\"}" >/dev/null; }

customer Upendo Massawe 50000000
U_TOKEN=$TOKEN U_DEVICE=$DEVICE U_ACCT=$ACCT U_NUMBER=$NUMBER U_PHONE=$PHONE
customer Baraka Mrema 3000000
B_TOKEN=$TOKEN B_DEVICE=$DEVICE B_ACCT=$ACCT B_NUMBER=$NUMBER
n=$RANDOM

# --- Cardless: a code, paid out at an agent.
check "agents and ATMs, searchable" "200 true" "$(s=$(call GET '/v1/agents?q=dar' "$U_TOKEN"); echo "$s $(body '(.agents | length) > 0')")"
CODE='{"place":"agent","amount":10000000}'
check "a code needs a confirm token" "422 confirm_required" "$(s=$(call POST /v1/accounts/$U_ACCT/withdrawals "$U_TOKEN" "$CODE" "cash-$n-1"); echo "$s $(body .error.code)")"
check "TSh 100,000 at an agent: a six-digit code, TSh 700 fee" "201 open 6 70000" "$(s=$(call POST /v1/accounts/$U_ACCT/withdrawals "$U_TOKEN" "$CODE" "cash-$n-2" "$(confirm "$U_TOKEN" "$U_DEVICE")"); echo "$s $(body .status) $(body '.code | length') $(body .fee)")"
W1=$(body .id); C1=$(body .code)
check "  held at once: amount and fee" $((50000000 - 10000000 - 70000)) "$(balance "$U_TOKEN" "$U_ACCT")"
check "  never shown again" "null" "$(call GET /v1/withdrawals "$U_TOKEN" >/dev/null; body ".withdrawals[] | select(.id==\"$W1\") | .code")"
check "an ATM pays out in TSh 10,000s" "422 amount_step" "$(s=$(call POST /v1/accounts/$U_ACCT/withdrawals "$U_TOKEN" '{"place":"atm","amount":2500000}' "cash-$n-3" "$(confirm "$U_TOKEN" "$U_DEVICE")"); echo "$s $(body .error.field_codes.amount)")"
WRONG=$(printf '%06d' $(( (10#$C1 + 1) % 1000000 )))
check "the agent: a wrong code is refused" "422 code_refused" "$(s=$(payout "$U_PHONE" "$WRONG" 10000000); echo "$s $(jq -r .error.code $B)")"
check "  the right code with another amount, too" "422 code_refused" "$(s=$(payout "$U_PHONE" "$C1" 5000000); echo "$s $(jq -r .error.code $B)")"
check "  the right code and amount: pay out to Upendo M." "200 Upendo M." "$(s=$(payout "${U_PHONE/+255/0}" "$C1" 10000000); echo "$s $(jq -r .pay_to $B)")"
check "  once" "422 code_refused" "$(s=$(payout "$U_PHONE" "$C1" 10000000); echo "$s $(jq -r .error.code $B)")"
check "the code says used, by the agent" "used true" "$(call GET /v1/withdrawals "$U_TOKEN" >/dev/null; body ".withdrawals[] | select(.id==\"$W1\") | .status, (.used_by != \"\")" | paste -sd' ')"
check "a second code, cancelled: all of it back" "200 cancelled $((50000000 - 10000000 - 70000))" "$(call POST /v1/accounts/$U_ACCT/withdrawals "$U_TOKEN" '{"place":"atm","amount":5000000}' "cash-$n-4" "$(confirm "$U_TOKEN" "$U_DEVICE")" >/dev/null; s=$(call DELETE /v1/withdrawals/$(body .id) "$U_TOKEN"); st=$(body .status); echo "$s $st $(balance "$U_TOKEN" "$U_ACCT")")"

# --- Standing orders: weekly to Baraka, from today; run by the job.
TODAY=$(TZ=Africa/Dar_es_Salaam date +%F); DOW=$(TZ=Africa/Dar_es_Salaam date +%u)
ORDER="{\"from_account_id\":\"$U_ACCT\",\"kind\":\"transfer\",\"to_account_number\":\"$B_NUMBER\",\"amount\":1000000,\"note\":\"Rent\",\"frequency\":\"weekly\",\"day\":$DOW,\"start_date\":\"$TODAY\"}"
check "a standing order needs the PIN" "422 confirm_required" "$(s=$(call POST /v1/standing-orders "$U_TOKEN" "$ORDER" "so-$n-1"); echo "$s $(body .error.code)")"
check "weekly, TSh 10,000 to Baraka M., due today" "201 active $TODAY Baraka M." "$(s=$(call POST /v1/standing-orders "$U_TOKEN" "$ORDER" "so-$n-2" "$(confirm "$U_TOKEN" "$U_DEVICE")"); echo "$s $(body .status) $(body .next_run) $(body .payee_name)")"
SO=$(body .id)
check "a GePG bill can't be one" "422 invalid_kind" "$(s=$(call POST /v1/standing-orders "$U_TOKEN" "{\"from_account_id\":\"$U_ACCT\",\"kind\":\"gepg\",\"amount\":1000000,\"frequency\":\"monthly\",\"day\":1,\"start_date\":\"$TODAY\"}" "so-$n-3" "$(confirm "$U_TOKEN" "$U_DEVICE")"); echo "$s $(body .error.field_codes.kind)")"
NOW=$(TZ=Africa/Dar_es_Salaam date +%FT%T+03:00)
run standing-orders "$NOW"
check "the job paid it: TSh 10,000 and the TSh 500 fee" $((50000000 - 10000000 - 70000 - 1000000 - 50000)) "$(balance "$U_TOKEN" "$U_ACCT")"
run standing-orders "$NOW"
check "  again the same day: nothing more" $((50000000 - 10000000 - 70000 - 1000000 - 50000)) "$(balance "$U_TOKEN" "$U_ACCT")"
check "  one run, paid; next in a week" "200 1 paid $(TZ=Africa/Dar_es_Salaam date -d '+7 days' +%F)" "$(s=$(call GET /v1/standing-orders/$SO "$U_TOKEN"); echo "$s $(body '.runs | length') $(body '.runs[0].result') $(body .next_run)")"
check "paused: no PIN" "200 paused" "$(s=$(call PATCH /v1/standing-orders/$SO "$U_TOKEN" '{"status":"paused"}'); echo "$s $(body .status)")"
check "cancelled" "200 cancelled" "$(s=$(call DELETE /v1/standing-orders/$SO "$U_TOKEN"); echo "$s $(body .status)")"
# One Baraka can't pay: three weeks of failures pause it.
BIG="{\"from_account_id\":\"$B_ACCT\",\"kind\":\"transfer\",\"to_account_number\":\"$U_NUMBER\",\"amount\":5000000,\"frequency\":\"weekly\",\"day\":$DOW,\"start_date\":\"$TODAY\"}"
call POST /v1/standing-orders "$B_TOKEN" "$BIG" "so-$n-4" "$(confirm "$B_TOKEN" "$B_DEVICE")" >/dev/null; SO2=$(body .id)
for w in 0 7 14; do run standing-orders "$(TZ=Africa/Dar_es_Salaam date -d "+$w days" +%FT06:30:00+03:00)"; done
check "three failures in a row: paused, not enough money" "paused 3 insufficient_funds" "$(call GET /v1/standing-orders/$SO2 "$B_TOKEN" >/dev/null; echo "$(body .status) $(body .failures) $(body '.runs[0].reason')")"
check "  and nothing left Baraka's account: his TSh 30,000 and Upendo's TSh 10,000" 4000000 "$(balance "$B_TOKEN" "$B_ACCT")"
call DELETE /v1/standing-orders/$SO2 "$B_TOKEN" >/dev/null

# --- Requests: Upendo asks Baraka; he pays one and declines another.
check "asking takes no PIN" "201 pending outgoing" "$(s=$(call POST /v1/requests "$U_TOKEN" "{\"account_id\":\"$U_ACCT\",\"payer_account_number\":\"$B_NUMBER\",\"amount\":2000000,\"note\":\"Lunch\"}"); echo "$s $(body .status) $(body .direction)")"
RQ=$(body .id)
check "not of yourself" "422 same_customer" "$(s=$(call POST /v1/requests "$U_TOKEN" "{\"account_id\":\"$U_ACCT\",\"payer_account_number\":\"$U_NUMBER\",\"amount\":100000}"); echo "$s $(body .error.field_codes.payer_account_number)")"
check "Baraka sees it, asked of him by Upendo M." "incoming Upendo M. $U_NUMBER" "$(call GET /v1/requests "$B_TOKEN" >/dev/null; body ".requests[] | select(.id==\"$RQ\") | .direction, .name, .to_account_number" | paste -sd' ')"
check "paying another amount isn't paying it" "422 request_mismatch" "$(s=$(call POST /v1/accounts/$B_ACCT/transfers "$B_TOKEN" "{\"to_account_number\":\"$U_NUMBER\",\"amount\":1000000,\"request_id\":\"$RQ\"}" "rq-$n-1" "$(confirm "$B_TOKEN" "$B_DEVICE")"); echo "$s $(body .error.code)")"
check "paid as asked" "201 posted" "$(s=$(call POST /v1/accounts/$B_ACCT/transfers "$B_TOKEN" "{\"to_account_number\":\"$U_NUMBER\",\"amount\":2000000,\"note\":\"Lunch\",\"request_id\":\"$RQ\"}" "rq-$n-2" "$(confirm "$B_TOKEN" "$B_DEVICE")"); echo "$s $(body .status)")"
check "  the request says paid" "paid true" "$(call GET /v1/requests/$RQ "$U_TOKEN" >/dev/null; echo "$(body .status) $(body '.transfer_id != null')")"
check "  and can't be paid twice" "422 request_not_pending" "$(s=$(call POST /v1/accounts/$B_ACCT/transfers "$B_TOKEN" "{\"to_account_number\":\"$U_NUMBER\",\"amount\":2000000,\"request_id\":\"$RQ\"}" "rq-$n-3" "$(confirm "$B_TOKEN" "$B_DEVICE")"); echo "$s $(body .error.code)")"
call POST /v1/requests "$U_TOKEN" "{\"account_id\":\"$U_ACCT\",\"payer_account_number\":\"$B_NUMBER\",\"amount\":500000}" >/dev/null; RQ2=$(body .id)
check "Upendo can't decline her own" 404 "$(call POST /v1/requests/$RQ2/decline "$U_TOKEN")"
check "Baraka declines" "200 declined" "$(s=$(call POST /v1/requests/$RQ2/decline "$B_TOKEN"); echo "$s $(body .status)")"
call POST /v1/requests "$U_TOKEN" "{\"account_id\":\"$U_ACCT\",\"payer_account_number\":\"$B_NUMBER\",\"amount\":500000}" >/dev/null; RQ3=$(body .id)
run expire-requests "$(TZ=Africa/Dar_es_Salaam date -d '+8 days' +%FT%T+03:00)"
check "a week unpaid: expired" expired "$(call GET /v1/requests/$RQ3 "$U_TOKEN" >/dev/null; body .status)"

# --- Merchant QR codes on the rails' dev page.
check "a PNG to scan" "200 image/png" "$(curl -s -o /dev/null -w '%{http_code} %{content_type}' "$RAILS/dev/qr/123456.png?amount=35000")"
check "  its payload: BOT's merchant 123456, TSh 35,000" true "$(p=$(curl -s "$RAILS/dev/qr/123456.txt?amount=35000"); [[ $p == 000201* && $p == *tz.co.bot.merchant0106123456* && $p == *540535000* ]] && echo true)"

# --- The inboxes.
sleep 3
check "Upendo: cash out, standing order, request paid" "true true true" "$(call GET /v1/notifications "$U_TOKEN" >/dev/null; body '[([.notifications[].title] | index("Cash out") != null), ([.notifications[].title] | index("Standing order paid") != null), ([.notifications[].title] | index("Request paid") != null)] | map(tostring) | join(" ")')"
check "Baraka: asked, and paused" "true true" "$(call GET /v1/notifications "$B_TOKEN" >/dev/null; body '[([.notifications[].title] | index("Money request") != null), ([.notifications[].title] | index("Standing order paused") != null)] | map(tostring) | join(" ")')"

echo
echo "$PASS passed, $FAIL failed"
[[ $FAIL == 0 ]]
