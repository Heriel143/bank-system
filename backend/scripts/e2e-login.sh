#!/usr/bin/env bash
# End-to-end check of the app's sign-in: a PIN on a trusted phone, through the
# gateway, with the SMS codes read from Mailpit. Usage: scripts/e2e-login.sh .
# Needs the stack up, make admin and make seed-demo done. Development only.
set -uo pipefail
cd "$1"
API=http://localhost:8090
MAILPIT=http://localhost:8025
DEMO=$(grep '^DEMO_STAFF_PASSWORD=.' .env | tail -1 | cut -d= -f2-)
PW="correct horse battery staple"
PIN=4826
PASS=0; FAIL=0
check() { if [[ "$2" == "$3" ]]; then echo "PASS  $1"; PASS=$((PASS+1)); else echo "FAIL  $1: want $2, got $3"; FAIL=$((FAIL+1)); fi; }
B=$(mktemp); trap 'rm -f "$B"' EXIT
call() { # METHOD PATH TOKEN [JSON] -> status
  local a=(-s -o $B -w '%{http_code}' -X "$1" "$API$2" -H 'Content-Type: application/json')
  [[ -n "$3" ]] && a+=(-H "Authorization: Bearer $3"); [[ $# -ge 4 && -n "$4" ]] && a+=(-d "$4")
  local s; for _ in $(seq 1 20); do s=$(curl "${a[@]}"); [[ $s != 429 ]] && break; sleep 4; done; echo "$s"
}
body() { jq -r "$1" $B; }
staff() { call POST /v1/staff/auth/login "" "{\"email\":\"$1\",\"password\":\"$2\"}" >/dev/null; body .access_token; }
TELLER=$(staff teller.hq@bank.test "$DEMO"); KYC=$(staff kyc.hq@bank.test "$DEMO")

# code PHONE: the code in the latest text to PHONE, from Mailpit.
code() {
  local to="${1#+}@sms.kilele.test" id
  for _ in $(seq 1 20); do
    id=$(curl -s "$MAILPIT/api/v1/search?query=to:$to" | jq -r '.messages[0].ID // empty')
    [[ -n "$id" ]] && break; sleep 0.5
  done
  curl -s "$MAILPIT/api/v1/message/$id" | jq -r .Text | grep -o '[0-9]\{6\}' | head -1
}
mails() { curl -s "$MAILPIT/api/v1/search?query=to:$1" | jq -r '.messages_count // 0'; } # ADDRESS: how many

# A customer at HQ with an account and a PIN, the way the scripts make them.
n=$RANDOM$RANDOM; EMAIL="login$n@example.com"; PHONE=$(printf '+2557%08d' $((n % 100000000)))
call POST /v1/auth/register "" "{\"email\":\"$EMAIL\",\"password\":\"$PW\"}" >/dev/null
call POST /v1/auth/login "" "{\"email\":\"$EMAIL\",\"password\":\"$PW\"}" >/dev/null; TOKEN=$(body .access_token)
check "set a first PIN" 204 "$(call PUT /v1/auth/pin "$TOKEN" "{\"pin\":\"$PIN\"}")"
check "a run like 1234 is refused" "422 weak_pin" "$(s=$(call PUT /v1/auth/pin "$TOKEN" "{\"current_pin\":\"$PIN\",\"pin\":\"1234\"}"); echo "$s $(body .error.field_codes.pin)")"
call POST /v1/customers/me "$TOKEN" "{\"first_name\":\"Upendo\",\"last_name\":\"Massawe\",\"date_of_birth\":\"1988-08-08\",\"gender\":\"female\",\"phone\":\"$PHONE\",\"nida_number\":\"$(printf '%020d' $n)\",\"region\":\"Dar es Salaam\",\"district\":\"Ilala\",\"street\":\"Samora Avenue\",\"home_branch_id\":\"b7a2c3d4-0001-4a00-8000-000000000001\"}" >/dev/null
CUSTOMER=$(body .id)
curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=national_id -F file=@api/samples/national-id.pdf
curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=selfie -F file=@api/samples/selfie.jpg
call POST /v1/customers/me/kyc/submit "$TOKEN" >/dev/null
call POST /v1/staff/customers/$CUSTOMER/kyc/approve "$KYC" '{"risk_rating":"low"}' >/dev/null
call GET /v1/products "$TOKEN" >/dev/null
call POST /v1/accounts "$TOKEN" "{\"product_id\":\"$(body '.products[] | select(.code=="SAV-TZS") | .id')\"}" >/dev/null
ACCOUNT=$(body .account_number)
check "the customer has an account number" 13 "${#ACCOUNT}"

# --- A new phone: who you are, the code, the PIN.
start() { call POST /v1/auth/phone/start "" "{\"name\":\"$1\",\"account_number\":\"$ACCOUNT\",\"phone\":\"$2\"}"; }
check "a wrong name gets the same answer as anything else" "422 details_mismatch" "$(s=$(start "Upendo Juma" "$PHONE"); echo "$s $(body .error.code)")"
check "a wrong phone too" "422 details_mismatch" "$(s=$(start "Upendo Massawe" "+255700000001"); echo "$s $(body .error.code)")"
check "and no text went out" 0 "$(mails "${PHONE#+}@sms.kilele.test")"
LOCAL="0${PHONE:4:3} ${PHONE:7:3} ${PHONE:10:3}" # 07XX XXX XXX, as people type it
check "the right details, in any case, the phone as people type it" 201 "$(start "upendo  MASSAWE" "$LOCAL")"
CHALLENGE=$(body .challenge_id)
check "the phone, masked" "+255 ${PHONE:4:3} ••• ${PHONE:10:3}" "$(body .masked_phone)"
check "another code at once is too soon" "422 resend_too_soon" "$(s=$(start "Upendo Massawe" "$PHONE"); echo "$s $(body .error.code)")"
CODE=$(code "$PHONE")
check "the code arrived by (simulated) SMS" 6 "${#CODE}"
WRONG=000000; [[ $CODE == $WRONG ]] && WRONG=111111
check "a wrong code: 4 tries left" "422 wrong_code 4" "$(s=$(call POST /v1/auth/phone/verify "" "{\"challenge_id\":\"$CHALLENGE\",\"code\":\"$WRONG\"}"); echo "$s $(body .error.code) $(body .error.details.tries_left)")"
check "the right code" 200 "$(call POST /v1/auth/phone/verify "" "{\"challenge_id\":\"$CHALLENGE\",\"code\":\"$CODE\"}")"
PHONE_TOKEN=$(body .phone_token)
check "a wrong PIN: 3 tries left on this code" "422 wrong_pin 3" "$(s=$(call POST /v1/auth/phone/complete "" "{\"phone_token\":\"$PHONE_TOKEN\",\"pin\":\"9999\",\"device_name\":\"Test phone\"}"); echo "$s $(body .error.code) $(body .error.details.tries_left)")"
check "the right PIN: the phone is trusted" 200 "$(call POST /v1/auth/phone/complete "" "{\"phone_token\":\"$PHONE_TOKEN\",\"pin\":\"$PIN\",\"device_name\":\"Test phone\"}")"
DEVICE=$(body .device_id); SECRET=$(body .device_secret); ACCESS=$(body .access_token)
check "and that session works" 200 "$(call GET /v1/customers/me "$ACCESS")"
# Through the notification service now, from auth's event: give it a moment.
told=0; for _ in $(seq 1 20); do
  told=$(curl -s "$MAILPIT/api/v1/search?query=to:$EMAIL%20subject:%22new%20phone%22" | jq -r .messages_count)
  [[ $told != 0 ]] && break; sleep 0.5
done
check "the customer was told by email" 1 "$told"
inbox=""; for _ in $(seq 1 20); do
  call GET "/v1/notifications?kind=security" "$ACCESS" >/dev/null; inbox=$(body '[.notifications[].title] | index("New sign-in")')
  [[ $inbox != null ]] && break; sleep 0.5
done
check "and in the app's inbox" 0 "$inbox"
check "in Swahili too" "Kuingia kupya" "$(body '.notifications[] | select(.title=="New sign-in") | .title_sw')"
check "unread, under the bell" true "$(call GET /v1/notifications/unread-count "$ACCESS" >/dev/null; [[ $(body .unread) -ge 1 ]] && echo true)"
check "read them all" 200 "$(call POST /v1/notifications/read "$ACCESS" '{"all":true}')"
check "nothing unread" 0 "$(call GET /v1/notifications/unread-count "$ACCESS" >/dev/null; body .unread)"
check "the code can't be used twice" "422 code_used" "$(s=$(call POST /v1/auth/phone/complete "" "{\"phone_token\":\"$PHONE_TOKEN\",\"pin\":\"$PIN\"}"); echo "$s $(body .error.code)")"
check "the code is in no service's log" 0 "$(docker compose logs --no-color auth gateway core 2>/dev/null | grep -cw -- "$CODE")"

# --- After that: the PIN alone.
pin() { call POST /v1/auth/pin-login "" "{\"device_id\":\"$DEVICE\",\"device_secret\":\"$SECRET\",\"pin\":\"$1\"}"; }
check "sign in with the PIN" 200 "$(pin $PIN)"
ACCESS=$(body .access_token)

# --- Money moves only after the PIN, or the fingerprint, once more.
ACCOUNT_ID=$(call GET /v1/accounts "$ACCESS" >/dev/null; body '.accounts[0].id')
send() { # CONFIRM_TOKEN KEY
  curl -s -o $B -w '%{http_code}' -X POST "$API/v1/accounts/$ACCOUNT_ID/transfers" -H "Authorization: Bearer $ACCESS" \
    -H 'Content-Type: application/json' -H "Idempotency-Key: $2" ${1:+-H "X-Confirm-Token: $1"} \
    -d '{"to_account_number":"0010000000017","amount":100}'
}
check "a payment without a confirm token" "422 confirm_required" "$(s=$(send "" "e2e-$n-1"); echo "$s $(body .error.code)")"
check "a wrong PIN to confirm: 4 left" "422 wrong_pin 4" "$(s=$(call POST /v1/auth/confirm "$ACCESS" "{\"device_id\":\"$DEVICE\",\"pin\":\"9999\"}"); echo "$s $(body .error.code) $(body .error.details.tries_left)")"
check "the PIN confirms" 200 "$(call POST /v1/auth/confirm "$ACCESS" "{\"device_id\":\"$DEVICE\",\"pin\":\"$PIN\"}")"
CONFIRM=$(body .confirm_token)
check "then the payment gets past the check (to the balance: it's empty)" true "$(s=$(send "$CONFIRM" "e2e-$n-2"); [[ $(body .error.code) != confirm_required ]] && echo true)"
check "a confirm token works once" "422 confirm_required" "$(s=$(send "$CONFIRM" "e2e-$n-3"); echo "$s $(body .error.code)")"
check "fingerprint sign-in on, with the PIN" 200 "$(call POST /v1/auth/devices/$DEVICE/biometric "$ACCESS" "{\"pin\":\"$PIN\"}")"
BIO=$(body .biometric_secret)
check "sign in with the fingerprint" 200 "$(call POST /v1/auth/biometric-login "" "{\"device_id\":\"$DEVICE\",\"device_secret\":\"$SECRET\",\"biometric_secret\":\"$BIO\"}")"
check "confirm with the fingerprint" 200 "$(call POST /v1/auth/confirm "$ACCESS" "{\"device_id\":\"$DEVICE\",\"biometric_secret\":\"$BIO\"}")"
check "the phone list says so" true "$(call GET /v1/auth/devices "$ACCESS" >/dev/null; body '.devices[0].biometric')"
check "fingerprint off" 204 "$(call DELETE /v1/auth/devices/$DEVICE/biometric "$ACCESS")"
check "then it doesn't sign in" "422 biometric_off" "$(s=$(call POST /v1/auth/biometric-login "" "{\"device_id\":\"$DEVICE\",\"device_secret\":\"$SECRET\",\"biometric_secret\":\"$BIO\"}"); echo "$s $(body .error.code)")"
check "the right PIN starts the count again" 200 "$(pin $PIN)"
for left in 4 3 2 1; do
  check "a wrong PIN: $left left" "422 wrong_pin $left" "$(s=$(pin 9999); echo "$s $(body .error.code) $(body .error.details.tries_left)")"
done
check "the fifth: the phone isn't trusted any more" "422 device_not_trusted" "$(s=$(pin 9999); echo "$s $(body .error.code)")"
check "not even with the right PIN" "422 device_not_trusted" "$(s=$(pin $PIN); echo "$s $(body .error.code)")"

# --- Signing up in the app: email and PIN, no password; that phone trusted.
SIGNUP="signup$n@example.com"
check "sign up with a PIN" 201 "$(call POST /v1/auth/signup "" "{\"email\":\"$SIGNUP\",\"pin\":\"$PIN\",\"device_name\":\"Test phone\"}")"
DEVICE=$(body .device_id); SECRET=$(body .device_secret); ACCESS=$(body .access_token)
check "sign in on it with the PIN" 200 "$(pin $PIN)"
check "they have no password to sign in with" 401 "$(call POST /v1/auth/login "" "{\"email\":\"$SIGNUP\",\"password\":\"$PIN\"}")"
check "one trusted phone" "200 1" "$(s=$(call GET /v1/auth/devices "$ACCESS"); echo "$s $(body '.devices | length')")"
check "sign out of it" 204 "$(call DELETE /v1/auth/devices/$DEVICE "$ACCESS")"
check "then the PIN alone isn't enough" "422 device_not_trusted" "$(s=$(pin $PIN); echo "$s $(body .error.code)")"

echo
echo "$PASS passed, $FAIL failed"
[[ $FAIL == 0 ]]
