#!/usr/bin/env bash
# Demo data for the bank, through the gateway, the way people would make it:
# staff at both branches, cash in the vaults, and a few customers who passed
# KYC, with accounts and money in them, and loans: one paid out, one waiting
# for review; and a GePG bill for each of them to pay in the app. Safe to run
# again: what exists stays.
#
#   make seed-demo        (the stack must be up, and make admin done)
#
# Every demo staff member's password is DEMO_STAFF_PASSWORD, from .env; the
# first run adds one there if it's missing. Passwords are never printed.
set -euo pipefail
cd "$(dirname "$0")/.."

API=${API:-http://localhost:8090}
[[ -f .env ]] || { echo "no .env: cp .env.example .env, then make admin" >&2; exit 1; }
env_get() { grep -E "^$1=" .env | tail -1 | cut -d= -f2-; }
ADMIN_EMAIL=$(env_get ADMIN_EMAIL)
ADMIN_PASSWORD=$(env_get ADMIN_PASSWORD)
DEMO_PASSWORD=$(env_get DEMO_STAFF_PASSWORD || true)
if [[ -z "$DEMO_PASSWORD" ]]; then
  DEMO_PASSWORD=$(openssl rand -base64 24 | tr -d '/+=\n')
  printf '\n# Every demo staff member signs in with this, from make seed-demo.\nDEMO_STAFF_PASSWORD=%s\n' "$DEMO_PASSWORD" >> .env
  echo "added DEMO_STAFF_PASSWORD to .env"
fi
# Every demo customer signs in to the app with DEMO_CUSTOMER_PIN, made up the
# same way: four digits, never a run like 1234 or 1111, which the API refuses.
DEMO_PIN=$(env_get DEMO_CUSTOMER_PIN || true)
if [[ -z "$DEMO_PIN" ]]; then
  while :; do
    DEMO_PIN=$(printf '%04d' $(( $(od -An -N2 -tu2 /dev/urandom) % 10000 )))
    d=(${DEMO_PIN:0:1} ${DEMO_PIN:1:1} ${DEMO_PIN:2:1} ${DEMO_PIN:3:1})
    same=1 up=1 down=1
    for i in 1 2 3; do
      (( d[i] == d[i-1] )) || same=0
      (( d[i] == d[i-1] + 1 )) || up=0
      (( d[i] == d[i-1] - 1 )) || down=0
    done
    (( same || up || down )) || break
  done
  printf '\n# Every demo customer signs in to the app with this PIN, from make seed-demo.\nDEMO_CUSTOMER_PIN=%s\n' "$DEMO_PIN" >> .env
  echo "added DEMO_CUSTOMER_PIN to .env"
fi

HQ=b7a2c3d4-0001-4a00-8000-000000000001
BR2=b7a2c3d4-0002-4a00-8000-000000000002
BODY=$(mktemp); trap 'rm -f "$BODY"' EXIT

# call METHOD PATH TOKEN [JSON]: prints the status; the body is in $BODY.
# The gateway limits sign-ins per address: on a 429, wait and try again.
call() {
  local args=(-s -o "$BODY" -w '%{http_code}' -X "$1" "$API$2" -H 'Content-Type: application/json')
  [[ -n "$3" ]] && args+=(-H "Authorization: Bearer $3")
  [[ $# -ge 4 ]] && args+=(-d "$4")
  local status
  for _ in $(seq 1 20); do
    status=$(curl "${args[@]}")
    [[ $status != 429 ]] && break
    echo "  (rate limited: waiting 5s)" >&2
    sleep 5
  done
  echo "$status"
}
field() { jq -r "$1" "$BODY"; }
fail() { echo "seed-demo: $1: $(cat "$BODY")" >&2; exit 1; }

declare -A TOKENS # staff tokens, by email: each signs in once
staff_login() { # email password: sets TOKEN to a staff access token
  if [[ -z "${TOKENS[$1]:-}" ]]; then
    [[ $(call POST /v1/staff/auth/login "" "{\"email\":\"$1\",\"password\":\"$2\"}") == 200 ]] || fail "sign in as $1"
    TOKENS[$1]=$(field .access_token)
  fi
  TOKEN=${TOKENS[$1]}
}

echo "signing in as $ADMIN_EMAIL"
staff_login "$ADMIN_EMAIL" "$ADMIN_PASSWORD"; ADMIN=$TOKEN

# staff EMAIL NAME ROLE BRANCH: creates them once, with the demo password.
staff() {
  local status
  status=$(call POST /v1/staff/users "$ADMIN" \
    "{\"email\":\"$1\",\"full_name\":\"$2\",\"roles\":[\"$3\"],\"branch_id\":$4}")
  case $status in
    201) local temp; temp=$(field .temporary_password)
         [[ $(call POST /v1/staff/auth/password "" \
           "{\"email\":\"$1\",\"current_password\":\"$temp\",\"new_password\":\"$DEMO_PASSWORD\"}") == 204 ]] \
           || fail "set $1's password"
         echo "  staff: $1 ($3)" ;;
    409) ;; # there already
    *) fail "create $1" ;;
  esac
}
echo "staff"
staff manager.hq@bank.test "Amani Mwakyusa" branch_manager "\"$HQ\""
staff teller.hq@bank.test  "Zawadi Kimaro"  teller         "\"$HQ\""
staff kyc.hq@bank.test     "Baraka Mollel"  kyc_officer    "\"$HQ\""
staff manager.br2@bank.test "Rehema Mushi"  branch_manager "\"$BR2\""
staff teller.br2@bank.test  "Juma Ngowi"    teller         "\"$BR2\""
staff kyc.br2@bank.test     "Neema Lyimo"   kyc_officer    "\"$BR2\""
staff reviewer@bank.test    "Dana Massawe"  reviewer       null
staff loans.hq@bank.test    "Eliya Mrisho"  loan_officer   "\"$HQ\""
staff loans.br2@bank.test   "Halima Said"   loan_officer   "\"$BR2\""

# Cash in each vault, the first time only.
for b in hq br2; do
  staff_login "manager.$b@bank.test" "$DEMO_PASSWORD"; manager=$TOKEN
  call GET /v1/staff/vaults "$manager" >/dev/null
  if [[ $(field '[.vaults[] | select(.currency=="TZS")] | length') == 0 ]]; then
    branch=$([[ $b == hq ]] && echo $HQ || echo $BR2)
    for cash in "TZS 5000000000" "USD 2000000"; do
      set -- $cash
      [[ $(call POST /v1/staff/vaults/cash-in "$manager" \
        "{\"branch_id\":\"$branch\",\"currency\":\"$1\",\"amount\":$2,\"note\":\"Demo opening cash\"}") == 201 ]] \
        || fail "vault cash-in at $b"
    done
    echo "  vault: $b has TSh 50,000,000 and USD 20,000"
  fi
done

# customer BRANCH_CODE EMAIL FIRST LAST PHONE NIDA DEPOSIT_SHILLINGS: each
# step checks where they are first, so a run cut short picks up from there.
customer() {
  local b=$1 email=$2 first=$3 last=$4 phone=$5 nida=$6 deposit=$7
  local password="correct horse battery staple"
  local branch; branch=$([[ $b == hq ]] && echo $HQ || echo $BR2)
  [[ $(call POST /v1/auth/register "" "{\"email\":\"$email\",\"password\":\"$password\"}") =~ ^(201|409)$ ]] \
    || fail "register $email"
  [[ $(call POST /v1/auth/login "" "{\"email\":\"$email\",\"password\":\"$password\"}") == 200 ]] || fail "sign in as $email"
  local token; token=$(field .access_token)
  # Their PIN, for the app: set the first time, and the same one after that.
  [[ $(call PUT /v1/auth/pin "$token" "{\"current_pin\":\"$DEMO_PIN\",\"pin\":\"$DEMO_PIN\"}") == 204 ]] \
    || fail "set $email's PIN"

  if [[ $(call GET /v1/customers/me "$token") == 404 ]]; then
    [[ $(call POST /v1/customers/me "$token" "{\"first_name\":\"$first\",\"last_name\":\"$last\",
      \"date_of_birth\":\"1990-05-17\",\"gender\":\"female\",\"phone\":\"$phone\",\"nida_number\":\"$nida\",
      \"region\":\"Dar es Salaam\",\"district\":\"Ilala\",\"street\":\"Samora Avenue\",\"occupation\":\"Trader\",
      \"home_branch_id\":\"$branch\"}") == 201 ]] || fail "profile for $email"
  fi
  local id status; id=$(field .id); status=$(field .status)
  if [[ $status == pending_kyc || $status == rejected ]]; then
    curl -s -o /dev/null "$API/v1/customers/me/documents" -H "Authorization: Bearer $token" \
      -F type=national_id -F file=@api/samples/national-id.pdf
    curl -s -o /dev/null "$API/v1/customers/me/documents" -H "Authorization: Bearer $token" \
      -F type=selfie -F file=@api/samples/selfie.jpg
    [[ $(call POST /v1/customers/me/kyc/submit "$token") == 200 ]] || fail "submit KYC for $email"
    status=kyc_submitted
  fi
  if [[ $status == kyc_submitted ]]; then
    staff_login "kyc.$b@bank.test" "$DEMO_PASSWORD"; local kyc=$TOKEN
    [[ $(call POST "/v1/staff/customers/$id/kyc/approve" "$kyc" '{"risk_rating":"low"}') == 200 ]] || fail "approve $email"
  fi

  call GET /v1/accounts "$token" >/dev/null
  local account number balance
  account=$(field '[.accounts[] | select(.product.code=="SAV-TZS")][0].id')
  if [[ $account == null ]]; then
    call GET /v1/products "$token" >/dev/null
    local savings; savings=$(field '.products[] | select(.code=="SAV-TZS") | .id')
    [[ $(call POST /v1/accounts "$token" "{\"product_id\":\"$savings\"}") == 201 ]] || fail "open an account for $email"
    account=$(field .id)
  fi
  call GET "/v1/accounts/$account" "$token" >/dev/null
  number=$(field .account_number); balance=$(field .balance)
  if [[ $balance == 0 ]]; then
    # The teller takes their first deposit.
    staff_login "teller.$b@bank.test" "$DEMO_PASSWORD"; local teller=$TOKEN
    call POST /v1/staff/tills "$teller" '{"currency":"TZS"}' >/dev/null # opened, or open already
    [[ $(call POST /v1/staff/cash/deposit "$teller" "{\"account_id\":\"$account\",\"amount\":$((deposit * 100))}") =~ ^20[12]$ ]] \
      || fail "deposit for $email"
  fi
  ACCOUNT_NUMBER[$email]=$number; ACCOUNT_ID[$email]=$account; CUSTOMER_TOKEN[$email]=$token
  echo "  customer: $email, account $number"
}
declare -A ACCOUNT_NUMBER ACCOUNT_ID CUSTOMER_TOKEN
echo "customers"
customer hq  amina@example.com  Amina  Juma    +255754000101 19900517000000000101 750000
customer hq  baraka@example.com Baraka Kweka   +255754000102 19900517000000000102 1200000
customer br2 grace@example.com  Grace  Mrema   +255754000103 19900517000000000103 300000

# A few transfers between them. Fixed keys: a second run sends nothing more.
transfer() { # FROM_EMAIL TO_EMAIL SHILLINGS KEY NOTE
  local status confirm
  # Payments need a confirm token: the app's comes from the PIN; a script's,
  # in development, from the password it signed in with.
  [[ $(call POST /v1/auth/confirm "${CUSTOMER_TOKEN[$1]}" '{"password":"correct horse battery staple"}') == 200 ]] \
    || fail "confirm for $1"
  confirm=$(field .confirm_token)
  status=$(curl -s -o "$BODY" -w '%{http_code}' -X POST "$API/v1/accounts/${ACCOUNT_ID[$1]}/transfers" \
    -H "Authorization: Bearer ${CUSTOMER_TOKEN[$1]}" -H 'Content-Type: application/json' -H "Idempotency-Key: $4" \
    -H "X-Confirm-Token: $confirm" \
    -d "{\"to_account_number\":\"${ACCOUNT_NUMBER[$2]}\",\"amount\":$(($3 * 100)),\"note\":\"$5\"}")
  [[ $status =~ ^20[12]$ ]] || fail "transfer $1 to $2"
  echo "  transfer: $1 to $2, TSh $3: $(field .status)"
}
echo "transfers"
transfer amina@example.com  baraka@example.com 25000 seed-transfer-1 "Rent share"
transfer baraka@example.com grace@example.com  40000 seed-transfer-2 "School fees"
transfer grace@example.com  amina@example.com  10000 seed-transfer-3 "Thank you"

# loan EMAIL BRANCH PRODUCT_CODE SHILLINGS MONTHS INCOME_SHILLINGS UNTIL PURPOSE:
# the customer applies, then the branch's loan officer recommends and its
# manager approves and the officer disburses, as far as UNTIL (submitted or
# disbursed). It looks at their first application first, so a second run
# only finishes what's left.
loan() {
  local email=$1 b=$2 code=$3 amount=$4 months=$5 income=$6 until=$7 purpose=$8
  local token=${CUSTOMER_TOKEN[$email]}
  call GET /v1/loans "$token" >/dev/null
  local app status
  app=$(field '.applications[-1].id // empty'); status=$(field '.applications[-1].status // empty')
  if [[ -z $app ]]; then
    call GET /v1/loan-products "$token" >/dev/null
    local product; product=$(field ".products[] | select(.code==\"$code\") | .id")
    [[ $(call POST /v1/loans/applications "$token" "{\"product_id\":\"$product\",\"amount\":$((amount * 100)),
      \"term_months\":$months,\"purpose\":\"$purpose\",\"monthly_income\":$((income * 100)),
      \"repayment_account_id\":\"${ACCOUNT_ID[$email]}\"}") == 201 ]] || fail "loan application for $email"
    app=$(field .id); status=submitted
  fi
  staff_login "loans.$b@bank.test" "$DEMO_PASSWORD"; local officer=$TOKEN
  staff_login "manager.$b@bank.test" "$DEMO_PASSWORD"; local manager=$TOKEN
  if [[ $until == disbursed && $status == submitted ]]; then
    [[ $(call POST "/v1/staff/loan-applications/$app/recommend" "$officer" '{"reason":"Payslips and bank statements checked"}') == 200 ]] \
      || fail "recommend $email's loan"
    status=recommended
  fi
  if [[ $until == disbursed && $status == recommended ]]; then
    [[ $(call POST "/v1/staff/loan-applications/$app/approve" "$manager" '{"reason":"Within policy"}') == 200 ]] \
      || fail "approve $email's loan"
    status=approved
  fi
  if [[ $until == disbursed && $status == approved ]]; then
    [[ $(call POST "/v1/staff/loan-applications/$app/disburse" "$officer") =~ ^20[12]$ ]] || fail "disburse $email's loan"
    status=disbursed
  fi
  echo "  loan: $email, $code TSh $amount over $months months: $status"
}
echo "loans"
loan baraka@example.com hq  LN-SALARY    2000000 12 1500000 disbursed "Stock for the shop"
loan grace@example.com  br2 LN-EMERGENCY 500000  6  600000  submitted "Hospital bill"

# GePG bills for the customers to pay in the app, from the simulated outside
# world (rails). Each once: a bill already issued for that payer stays.
RAILS=${RAILS:-http://localhost:8087}
bill() { # PAYER INSTITUTION DESCRIPTION SHILLINGS PAY_TYPE
  local control
  curl -sf "$RAILS/dev/gepg/bills" -o "$BODY" || fail "list GePG bills (is rails up?)"
  control=$(jq -r --arg p "$1" --arg d "$3" '[.bills[] | select(.payer==$p and .description==$d)][0].control_number // empty' "$BODY")
  if [[ -z $control ]]; then
    curl -sf -X POST "$RAILS/dev/gepg/bills" -H 'Content-Type: application/json' -o "$BODY" \
      -d "{\"institution\":\"$2\",\"description\":\"$3\",\"payer\":\"$1\",\"amount\":$(($4 * 100)),\"pay_type\":\"$5\"}" \
      || fail "issue a GePG bill for $1"
    control=$(field .control_number)
  fi
  echo "  GePG bill: $1, $3, TSh $4 ($5): $control"
}
echo "GePG bills"
bill "Amina Juma"   "Tanzania Revenue Authority" "Motor vehicle licence 2027" 150000 exact
bill "Baraka Kweka" "Dar es Salaam City Council" "Business licence 2027"      200000 exact
bill "Grace Mrema"  "University of Dar es Salaam" "Tuition, semester 1"       850000 partial

echo "done: sign in to the staff API as manager.hq@bank.test, teller.br2@bank.test, ... with DEMO_STAFF_PASSWORD"
echo "      and to the app on a new phone with a customer's name, account number and phone, then DEMO_CUSTOMER_PIN"
