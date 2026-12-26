#!/usr/bin/env bash
# End-to-end check of 5d, through the gateway: cards from the vault,
# virtual and physical, and shops on the rails' card network taking them:
# holds, settling, refunds, reversals, every decline switch, the card PIN,
# hold expiry and physical delivery by their jobs.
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
  call POST /v1/auth/signup "" "{\"email\":\"card$n@example.com\",\"pin\":\"$PIN\",\"device_name\":\"Test phone\"}" >/dev/null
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

shop() { # SHOP PAN EXP_MONTH EXP_YEAR AMOUNT [CVV] [ENTRY] [PIN] -> status; never settles by itself
  local d; d=$(jq -nc --arg s "$1" --arg p "$2" --argjson m "$3" --argjson y "$4" --argjson a "$5" --arg c "${6:-}" --arg e "${7:-}" --arg pin "${8:-}" \
    '{shop:$s,pan:$p,exp_month:$m,exp_year:$y,amount:$a,cvv:$c,entry:$e,pin:$pin,auto_settle:false}')
  curl -s -o $B -w '%{http_code}' -X POST $RAILS/dev/cards/pay -H 'Content-Type: application/json' -d "$d"
}
net() { curl -s -o $B -w '%{http_code}' -X POST "$RAILS/dev/cards/$1/$2" -H 'Content-Type: application/json' ${3:+-d "{\"amount\":$3}"}; }
outcome() { echo "$(jq -r .status $B) $(jq -r '.reason // ""' $B)" | sed 's/ $//'; }

customer Neema Lyimo 50000000
n=$RANDOM
START=50000000

# --- A virtual card: free, active at once, its number only from the vault.
check "a current account offers cards: physical TSh 5,000" 500000 "$(call GET /v1/products "$TOKEN" >/dev/null; body '.products[] | select(.code=="CUR-TZS") | .card_fee')"
V="{\"account_id\":\"$ACCT\",\"kind\":\"virtual\"}"
check "a card needs a confirm token" "422 confirm_required" "$(s=$(call POST /v1/cards "$TOKEN" "$V" "card-$n-1"); echo "$s $(body .error.code)")"
check "virtual: active, free, its last 4" "201 active 0 4" "$(s=$(call POST /v1/cards "$TOKEN" "$V" "card-$n-2" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .status) $(body .fee) $(body '.last4 | length')")"
VC=$(body .id); VL4=$(body .last4); VM=$(body .exp_month); VY=$(body .exp_year)
check "  again, same key: the same card" "201 $VC" "$(s=$(call POST /v1/cards "$TOKEN" "$V" "card-$n-2" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .id)")"
check "  one virtual card per account" "422 card_exists" "$(s=$(call POST /v1/cards "$TOKEN" "$V" "card-$n-3" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .error.code)")"
check "the list never has the number" "1 null" "$(call GET /v1/cards "$TOKEN" >/dev/null; echo "$(body '.cards | length') $(body '.cards[0].pan')")"
check "show details needs the PIN" "422 confirm_required" "$(s=$(call POST /v1/cards/$VC/reveal "$TOKEN"); echo "$s $(body .error.code)")"
check "  then: 16 digits on BIN 983401, ending as it should, a 3-digit CVV" "200 16 983401 $VL4 3" "$(s=$(call POST /v1/cards/$VC/reveal "$TOKEN" "" "" "$(confirm "$TOKEN" "$DEVICE")"); p=$(body .pan); echo "$s ${#p} ${p:0:6} ${p:12:4} $(body '.cvv | length')")"
PAN=$(body .pan); CVV=$(body .cvv)
check "  and not cached" "no-store" "$(curl -s -D - -o /dev/null -X POST $API/v1/cards/$VC/reveal -H "Authorization: Bearer $TOKEN" -H "X-Confirm-Token: $(confirm "$TOKEN" "$DEVICE")" | tr -d '\r' | sed -n 's/^[Cc]ache-[Cc]ontrol: //p')"

# --- Shops take it.
check "Zanzi Online Store, TSh 64,500: approved" "200 approved" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY 6450000 "$CVV"); echo "$s $(outcome)")"
ZREF=$(jq -r .network_ref $B)
check "  held: the balance is down" $((START - 6450000)) "$(balance "$TOKEN" "$ACCT")"
check "  pending in the card's activity, spent today" "held 6450000 Zanzi Online Store" "$(call GET /v1/cards/$VC "$TOKEN" >/dev/null; echo "$(body '.activity[0].status') $(body .spent_today) $(body '.activity[0].merchant')")"
check "a wrong security code" "200 declined cvv_wrong" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY 100000 999); [[ $CVV == 999 ]] && s=$(shop SHOP-ZANZI "$PAN" $VM $VY 100000 998); echo "$s $(outcome)")"
check "a wrong expiry" "200 declined expiry_wrong" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $((VY + 1)) 100000 "$CVV"); echo "$s $(outcome)")"
check "a virtual card at a till" "200 declined virtual_online_only" "$(s=$(shop SHOP-PLAZA "$PAN" $VM $VY 100000); echo "$s $(outcome)")"
check "Safari Gear, Nairobi, US\$ 10: use abroad is off" "200 declined abroad_off" "$(s=$(shop SHOP-SAFARI "$PAN" $VM $VY 1000 "$CVV"); echo "$s $(outcome)")"
check "  turning it on needs the PIN" "422 confirm_required" "$(s=$(call PATCH /v1/cards/$VC "$TOKEN" '{"abroad":true}'); echo "$s $(body .error.code)")"
check "  on" "200 true" "$(s=$(call PATCH /v1/cards/$VC "$TOKEN" '{"abroad":true}' "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .abroad)")"
check "  approved, in dollars" "200 approved USD" "$(s=$(shop SHOP-SAFARI "$PAN" $VM $VY 1000 "$CVV"); echo "$s $(outcome) $(jq -r .currency $B)")"
SREF=$(jq -r .network_ref $B); SPAY=$(jq -r .customer_pays $B)
check "  in shillings, with the 2.5% fee" true "$(call GET /v1/cards/$VC "$TOKEN" >/dev/null; f=$(body ".activity[] | select(.shop_currency==\"USD\" and .status==\"held\") | .fx_fee"); a=$(body ".activity[] | select(.shop_currency==\"USD\" and .status==\"held\") | .amount"); [[ $a == "$SPAY" && $f -gt 0 && $((a * 25 / 1025 - f)) -le 1 && $((f - a * 25 / 1025)) -le 1 ]] && echo true)"
HELD=$((6450000 + SPAY))
check "freezing takes no PIN" "200 true" "$(s=$(call PATCH /v1/cards/$VC "$TOKEN" '{"frozen":true}'); echo "$s $(body .frozen)")"
check "  frozen: declined" "200 declined card_frozen" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY 100000 "$CVV"); echo "$s $(outcome)")"
check "  unfreezing does" "422 confirm_required" "$(s=$(call PATCH /v1/cards/$VC "$TOKEN" '{"frozen":false}'); echo "$s $(body .error.code)")"
check "  unfrozen" "200 false" "$(s=$(call PATCH /v1/cards/$VC "$TOKEN" '{"frozen":false}' "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .frozen)")"
call PATCH /v1/cards/$VC "$TOKEN" '{"online":false}' >/dev/null
check "online payments off: declined" "200 declined online_off" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY 100000 "$CVV"); echo "$s $(outcome)")"
call PATCH /v1/cards/$VC "$TOKEN" '{"online":true}' "" "$(confirm "$TOKEN" "$DEVICE")" >/dev/null
check "more than the balance" "200 declined insufficient_funds" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY $((START - HELD + 100)) "$CVV"); echo "$s $(outcome)")"
check "declines are kept, with why" true "$(call GET /v1/cards/$VC "$TOKEN" >/dev/null; [[ $(body '[.activity[] | select(.status=="declined")] | length') -ge 6 ]] && echo true)"
check "  and nothing more left the account" $((START - HELD)) "$(balance "$TOKEN" "$ACCT")"

# --- The network settles, reverses and refunds.
check "the shop takes less than it held: TSh 60,000" "200 settled 6000000" "$(s=$(net "$ZREF" settle 6000000); echo "$s $(jq -r .status $B) $(jq -r .settled $B)")"
check "  the rest comes back" $((START - 6000000 - SPAY)) "$(balance "$TOKEN" "$ACCT")"
check "  no more than was held" 422 "$(net "$ZREF" settle 1)"
check "a refund of TSh 20,000" "200 2000000" "$(s=$(net "$ZREF" refund 2000000); echo "$s $(jq -r .refunded $B)")"
check "  back in the account" $((START - 4000000 - SPAY)) "$(balance "$TOKEN" "$ACCT")"
check "  not more than was settled" 422 "$(net "$ZREF" refund 4000001)"
check "Safari Gear reverses its hold" "200 reversed" "$(s=$(net "$SREF" reverse); echo "$s $(jq -r .status $B)")"
check "  all of it back" $((START - 4000000)) "$(balance "$TOKEN" "$ACCT")"
check "a hold the shop never settles" "200 approved" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY 1000000 "$CVV"); echo "$s $(outcome)")"
check "  the statement says Pending" true "$(call GET "/v1/accounts/$ACCT/transactions?limit=5" "$TOKEN" >/dev/null; body '[.entries[] | select(.amount==1000000)][0].pending')"
check "  a settled line doesn't" null "$(body '[.entries[] | select(.amount==6450000)][0].pending')"
run expire-card-holds "$(TZ=Africa/Dar_es_Salaam date -d '+8 days' +%FT%T+03:00)"
check "  comes back after 7 days, by the job" $((START - 4000000)) "$(balance "$TOKEN" "$ACCT")"
check "  and says so" released "$(call GET /v1/cards/$VC "$TOKEN" >/dev/null; body '[.activity[] | select(.amount==1000000)][0].status')"

# --- A physical card: ordered, at the branch by the job, switched on.
P="{\"account_id\":\"$ACCT\",\"kind\":\"physical\",\"branch_id\":\"b7a2c3d4-0001-4a00-8000-000000000001\"}"
check "physical: ordered, TSh 5,000, ready in 2 days at Main Branch" "201 ordered 500000 $(TZ=Africa/Dar_es_Salaam date -d '+2 days' +%F) Main Branch" "$(s=$(call POST /v1/cards "$TOKEN" "$P" "card-$n-4" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .status) $(body .fee) $(body .ready_on) $(body .branch)")"
PC=$(body .id); PL4=$(body .last4); PM=$(body .exp_month); PY=$(body .exp_year)
check "  the fee is paid" $((START - 4000000 - 500000)) "$(balance "$TOKEN" "$ACCT")"
check "  can't be switched on before it's there" "422 card_not_ready" "$(s=$(call POST /v1/cards/$PC/activate "$TOKEN" "{\"last4\":\"$PL4\",\"pin\":\"2580\"}" "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .error.code)")"
run card-deliveries "$(TZ=Africa/Dar_es_Salaam date -d '+2 days' +%FT07:00:00+03:00)"
check "  at the branch, by the job" ready "$(call GET /v1/cards/$PC "$TOKEN" >/dev/null; body .status)"
WRONG4=$(printf '%04d' $(( (10#$PL4 + 1) % 10000 )))
check "  the wrong last 4" "422 last4_wrong" "$(s=$(call POST /v1/cards/$PC/activate "$TOKEN" "{\"last4\":\"$WRONG4\",\"pin\":\"2580\"}" "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .error.code)")"
check "  a PIN too easy to guess" "422 weak_pin" "$(s=$(call POST /v1/cards/$PC/activate "$TOKEN" "{\"last4\":\"$PL4\",\"pin\":\"1234\"}" "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .error.field_codes.pin)")"
check "  switched on, with its PIN" "200 active true" "$(s=$(call POST /v1/cards/$PC/activate "$TOKEN" "{\"last4\":\"$PL4\",\"pin\":\"2580\"}" "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .status) $(body .pin_set)")"
call POST /v1/cards/$PC/reveal "$TOKEN" "" "" "$(confirm "$TOKEN" "$DEVICE")" >/dev/null; PPAN=$(body .pan)
check "  on BIN 983402" 983402 "${PPAN:0:6}"
check "chip at Shoppers Plaza without the PIN" "200 declined pin_required" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 2500000 "" chip); echo "$s $(outcome)")"
check "  with it" "200 approved" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 2500000 "" chip 2580); echo "$s $(outcome)")"
check "a tap under TSh 100,000: no PIN" "200 approved contactless" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 3000000); echo "$s $(outcome) $(jq -r .entry $B)")"
check "  over it: the PIN" "200 declined pin_required" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 12000000); echo "$s $(outcome)")"
call PATCH /v1/cards/$PC "$TOKEN" '{"contactless":false}' >/dev/null
check "tap to pay off" "200 declined contactless_off" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 3000000); echo "$s $(outcome)")"
check "the ATM at Posta: TSh 40,000, settled at once" "200 settled" "$(s=$(shop SHOP-ATM "$PPAN" $PM $PY 4000000 "" atm 2580); echo "$s $(outcome)")"
check "three wrong PINs" "pin_wrong pin_wrong pin_blocked" "$(for p in 1111 2222 3333; do shop SHOP-PLAZA "$PPAN" $PM $PY 100000 "" chip $p >/dev/null; jq -r .reason $B; done | paste -sd' ')"
check "  then the right one is refused too" "200 declined pin_blocked" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 100000 "" chip 2580); echo "$s $(outcome)")"
check "  the card says so; online still works" "true 200 approved" "$(call GET /v1/cards/$PC "$TOKEN" >/dev/null; b=$(body .pin_blocked); s=$(shop SHOP-ZANZI "$PPAN" $PM $PY 100000 "$(call POST /v1/cards/$PC/reveal "$TOKEN" "" "" "$(confirm "$TOKEN" "$DEVICE")" >/dev/null; body .cvv)"); echo "$b $s $(outcome)")"
check "  a new PIN, with the app PIN" "200 false" "$(s=$(call PUT /v1/cards/$PC/pin "$TOKEN" '{"pin":"7319"}' "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .pin_blocked)")"
check "  and it works" "200 approved" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 100000 "" chip 7319); echo "$s $(outcome)")"
check "a virtual card has no PIN" "422 card_pin_virtual" "$(s=$(call PUT /v1/cards/$VC/pin "$TOKEN" '{"pin":"7319"}' "" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $(body .error.code)")"

# --- The card's own daily limit.
check "lowered to TSh 1,000: no PIN" 200 "$(call PUT /v1/accounts/$ACCT/limits "$TOKEN" '{"channel":"card","limit":100000}')"
check "  over it: declined" "200 declined limit_exceeded" "$(s=$(shop SHOP-PLAZA "$PPAN" $PM $PY 200000 "" chip 7319); echo "$s $(outcome)")"
call PUT /v1/accounts/$ACCT/limits "$TOKEN" '{"channel":"card","limit":100000000}' "" "$(confirm "$TOKEN" "$DEVICE")" >/dev/null

# --- Replaced and cancelled.
check "replace the virtual card: a new number" "201 true" "$(s=$(call POST /v1/cards/$VC/replace "$TOKEN" "" "card-$n-5" "$(confirm "$TOKEN" "$DEVICE")"); echo "$s $([[ $(body .id) != "$VC" ]] && echo true)")"
VC2=$(body .id)
check "  the old number stops working" "200 declined card_closed" "$(s=$(shop SHOP-ZANZI "$PAN" $VM $VY 100000 "$CVV"); echo "$s $(outcome)")"
check "cancel the new one" "200 cancelled" "$(s=$(call DELETE /v1/cards/$VC2 "$TOKEN"); echo "$s $(body .status)")"

# --- The inbox.
sleep 3
check "notes: a payment, a decline, ready, PIN blocked, a refund" "true true true true true" "$(call GET '/v1/notifications?limit=100' "$TOKEN" >/dev/null; body '[.notifications[].title] as $t | [("Card payment","Card declined","Your card is ready","Card PIN blocked","Card refund") | . as $x | ($t | index($x) != null)] | map(tostring) | join(" ")')"
check "  each opens its card" true "$(body '[.notifications[] | select(.title | startswith("Card") or startswith("Your card")) | .link | startswith("card:")] | all')"

echo
echo "$PASS passed, $FAIL failed"
[[ $FAIL == 0 ]]
