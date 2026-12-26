#!/usr/bin/env bash
# End-to-end check of payments out of the bank, through the gateway: TIPS to
# a phone wallet, GePG bills, a biller, the customer's own limits, and the
# confirm token on every one. The outside world is the rails service.
# Usage: scripts/e2e-pay.sh .   Needs make admin and make seed-demo done.
set -uo pipefail
cd "$1"
API=http://localhost:8090
RAILS=http://localhost:8087
DEMO=$(grep '^DEMO_STAFF_PASSWORD=.' .env | tail -1 | cut -d= -f2-)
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
TELLER=$(staff teller.hq@bank.test "$DEMO"); KYC=$(staff kyc.hq@bank.test "$DEMO")

# A new customer, signed up in the app with a PIN, KYC approved, with a
# current account holding TSh 500,000.
n=$RANDOM$RANDOM
call POST /v1/auth/signup "" "{\"email\":\"pay$n@example.com\",\"pin\":\"$PIN\",\"device_name\":\"Test phone\"}" >/dev/null
DEVICE=$(body .device_id); TOKEN=$(body .access_token)
call POST /v1/customers/me "$TOKEN" "{\"first_name\":\"Upendo\",\"last_name\":\"Massawe\",\"date_of_birth\":\"1988-08-08\",\"gender\":\"female\",\"phone\":\"$(printf '+2557%08d' $((n % 100000000)))\",\"nida_number\":\"$(printf '%020d' $n)\",\"region\":\"Dar es Salaam\",\"district\":\"Ilala\",\"street\":\"Samora Avenue\",\"home_branch_id\":\"b7a2c3d4-0001-4a00-8000-000000000001\"}" >/dev/null
CUST=$(body .id)
curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=national_id -F file=@api/samples/national-id.pdf
curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=selfie -F file=@api/samples/selfie.jpg
call POST /v1/customers/me/kyc/submit "$TOKEN" >/dev/null
call POST /v1/staff/customers/$CUST/kyc/approve "$KYC" '{"risk_rating":"low"}' >/dev/null
call GET /v1/products "$TOKEN" >/dev/null
call POST /v1/accounts "$TOKEN" "{\"product_id\":\"$(body '.products[] | select(.code=="CUR-TZS") | .id')\"}" >/dev/null; ACCT=$(body .id)
call POST /v1/staff/tills "$TELLER" '{"currency":"TZS"}' >/dev/null
call POST /v1/staff/cash/deposit "$TELLER" "{\"account_id\":\"$ACCT\",\"amount\":50000000}" >/dev/null
balance() { call GET /v1/accounts/$ACCT "$TOKEN" >/dev/null; body .balance; }
confirm() { call POST /v1/auth/confirm "$TOKEN" "{\"device_id\":\"$DEVICE\",\"pin\":\"$PIN\"}" >/dev/null; body .confirm_token; }
check "the account holds TSh 500,000" 50000000 "$(balance)"

# --- TIPS: to a phone wallet.
check "banks and wallets on TIPS" "200 9" "$(s=$(call GET /v1/tips/institutions "$TOKEN"); echo "$s $(body '.institutions | length')")"
check "TIPS checks the name" "200 Neema Lyimo 255754123456" "$(s=$(call POST /v1/tips/lookup "$TOKEN" '{"institution":"MPESA","account":"0754 123 456"}'); echo "$s $(body .name) $(body .account)")"
check "a number no one has" "422 payee_not_found" "$(s=$(call POST /v1/tips/lookup "$TOKEN" '{"institution":"MPESA","account":"0754123000"}'); echo "$s $(body .error.field_codes.account)")"
TIPS='{"institution":"MPESA","account":"0754123456","amount":5000000}'
check "a payment needs a confirm token" "422 confirm_required" "$(s=$(call POST /v1/accounts/$ACCT/tips "$TOKEN" "$TIPS" "e2e-$n-1"); echo "$s $(body .error.code)")"
C=$(confirm)
check "TSh 50,000 to M-Pesa: sent, TSh 1,000 fee" "201 sent 100000" "$(s=$(call POST /v1/accounts/$ACCT/tips "$TOKEN" "$TIPS" "e2e-$n-2" "$C"); echo "$s $(body .status) $(body .fee)")"
PAY1=$(body .id); RECEIPT=$(body .receipt)
check "  with a TIPS reference" true "$([[ $RECEIPT == TIPS* ]] && echo true)"
check "the same request again: the same payment" "$PAY1" "$(call POST /v1/accounts/$ACCT/tips "$TOKEN" "$TIPS" "e2e-$n-2" "$C" >/dev/null; body .id)"
check "the money and the fee left" $((50000000 - 5000000 - 100000)) "$(balance)"
check "the statement says who was paid" "TIPS to Neema Lyimo, M-Pesa 255754123456" "$(call GET /v1/accounts/$ACCT/transactions "$TOKEN" >/dev/null; body '.entries[1].description')"
check "a closed account: the money comes back" "201 refunded account_closed" "$(s=$(call POST /v1/accounts/$ACCT/tips "$TOKEN" '{"institution":"NMB","account":"20110034999","amount":1000000}' "e2e-$n-3" "$(confirm)"); echo "$s $(body .status) $(body .failure_reason)")"
check "  fee and all" $((50000000 - 5000000 - 100000)) "$(balance)"

# --- GePG: a bill issued on the rails' dev page, exact, then one in parts.
issue() { curl -s -X POST $RAILS/dev/gepg/bills -H 'Content-Type: application/json' -d "{\"institution\":\"TRA\",\"description\":\"Road licence\",\"payer\":\"Upendo Massawe\",\"amount\":$1,\"pay_type\":\"$2\"}" | jq -r .control_number; }
EXACT=$(issue 2500000 exact)
check "the bill is found" "200 open TRA 2500000" "$(s=$(call GET /v1/gepg/$EXACT "$TOKEN"); echo "$s $(body .status) $(body .institution) $(body .due)")"
check "part of an exact bill" "422 bill_amount" "$(s=$(call POST /v1/accounts/$ACCT/bills "$TOKEN" "{\"control_number\":\"$EXACT\",\"amount\":1000000}" "e2e-$n-4" "$(confirm)"); echo "$s $(body .error.field_codes.amount)")"
check "paid in full: TSh 300 fee" "201 sent 2500000 30000" "$(s=$(call POST /v1/accounts/$ACCT/bills "$TOKEN" "{\"control_number\":\"$EXACT\",\"amount\":0}" "e2e-$n-5" "$(confirm)"); echo "$s $(body .status) $(body .amount) $(body .fee)")"
check "  with a GePG receipt" true "$([[ $(body .receipt) == EC* ]] && echo true)"
check "the bill says paid" paid "$(call GET /v1/gepg/$EXACT "$TOKEN" >/dev/null; body .status)"
check "paying it again" "422 bill_paid" "$(s=$(call POST /v1/accounts/$ACCT/bills "$TOKEN" "{\"control_number\":\"$EXACT\",\"amount\":0}" "e2e-$n-6" "$(confirm)"); echo "$s $(body .error.code)")"
PART=$(issue 10000000 partial)
check "part of a bill that allows it" "201 sent" "$(s=$(call POST /v1/accounts/$ACCT/bills "$TOKEN" "{\"control_number\":\"$PART\",\"amount\":4000000}" "e2e-$n-7" "$(confirm)"); echo "$s $(body .status)")"
check "  the rest still due" 6000000 "$(call GET /v1/gepg/$PART "$TOKEN" >/dev/null; body .due)"

# --- A biller: LUKU, with a token for the meter.
check "billers, LUKU first" "200 LUKU" "$(s=$(call GET /v1/billers "$TOKEN"); echo "$s $(body '.billers[0].code')")"
check "the meter's owner" 200 "$(call POST /v1/billers/LUKU/lookup "$TOKEN" '{"reference":"04123456789"}')"
check "a meter number too short" "422 invalid_reference" "$(s=$(call POST /v1/billers/LUKU/lookup "$TOKEN" '{"reference":"123"}'); echo "$s $(body .error.field_codes.reference)")"
check "TSh 20,000 of power: a 20-digit token" "201 sent 20" "$(s=$(call POST /v1/accounts/$ACCT/bills "$TOKEN" '{"biller":"LUKU","reference":"04123456789","amount":2000000}' "e2e-$n-8" "$(confirm)"); echo "$s $(body .status) $(body '.token | length')")"

# --- Her own limits.
check "five channels (cash and card too), each up to the product's TSh 20M" "200 5 2000000000" "$(s=$(call GET /v1/accounts/$ACCT/limits "$TOKEN"); echo "$s $(body '.limits | length') $(body '.limits[1].max')")"
check "  today's TIPS counted, not the refused one" 5000000 "$(body '.limits[1].used')"
check "lowering TIPS to TSh 60,000: no PIN" 200 "$(call PUT /v1/accounts/$ACCT/limits "$TOKEN" '{"channel":"tips","limit":6000000}')"
check "then TSh 20,000 more is over it" "422 own_limit" "$(s=$(call POST /v1/accounts/$ACCT/tips "$TOKEN" '{"institution":"MPESA","account":"0754123456","amount":2000000}' "e2e-$n-9" "$(confirm)"); echo "$s $(body .error.code)")"
check "raising it needs the PIN" "422 confirm_required" "$(s=$(call PUT /v1/accounts/$ACCT/limits "$TOKEN" '{"channel":"tips","limit":10000000}'); echo "$s $(body .error.code)")"
check "  and with it, goes" "200 10000000" "$(s=$(call PUT /v1/accounts/$ACCT/limits "$TOKEN" '{"channel":"tips","limit":10000000}' "" "$(confirm)"); echo "$s $(body '.limits[1].limit')")"
check "  not past the product's" "422 above_max" "$(s=$(call PUT /v1/accounts/$ACCT/limits "$TOKEN" '{"channel":"tips","limit":3000000000}' "" "$(confirm)"); echo "$s $(body .error.field_codes.limit)")"

# --- The history, a receipt, and the inbox.
check "five payments, newest first" "200 5 biller" "$(s=$(call GET /v1/payments "$TOKEN"); echo "$s $(body '.payments | length') $(body '.payments[0].kind')")"
check "a receipt" "200 $RECEIPT" "$(s=$(call GET /v1/payments/$PAY1 "$TOKEN"); echo "$s $(body .receipt)")"
sleep 3
check "the inbox has a note for each, in both languages" "true true" "$(call GET '/v1/notifications?kind=money' "$TOKEN" >/dev/null; body '[([.notifications[].title] | index("Sent to Neema Lyimo") != null), ([.notifications[].title_sw] | index("Malipo yamerudishwa") != null)] | map(tostring) | join(" ")')"

echo
echo "$PASS passed, $FAIL failed"
[[ $FAIL == 0 ]]
