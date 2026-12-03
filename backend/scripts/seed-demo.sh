#!/usr/bin/env bash
# Demo data for the bank, through the gateway, the way people would make it:
# staff at both branches, cash in the vaults, and a few customers who passed
# KYC, with accounts and money in them. Safe to run again: what exists stays.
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
  DEMO_PASSWORD=$(LC_ALL=C tr -dc 'A-Za-z0-9' </dev/urandom | head -c 24)
  printf '\n# Every demo staff member signs in with this, from make seed-demo.\nDEMO_STAFF_PASSWORD=%s\n' "$DEMO_PASSWORD" >> .env
  echo "added DEMO_STAFF_PASSWORD to .env"
fi

HQ=b7a2c3d4-0001-4a00-8000-000000000001
BR2=b7a2c3d4-0002-4a00-8000-000000000002
BODY=$(mktemp); trap 'rm -f "$BODY"' EXIT

# call METHOD PATH TOKEN [JSON]: prints the status; the body is in $BODY.
call() {
  local args=(-s -o "$BODY" -w '%{http_code}' -X "$1" "$API$2" -H 'Content-Type: application/json')
  [[ -n "$3" ]] && args+=(-H "Authorization: Bearer $3")
  [[ $# -ge 4 ]] && args+=(-d "$4")
  curl "${args[@]}"
}
field() { jq -r "$1" "$BODY"; }
fail() { echo "seed-demo: $1: $(cat "$BODY")" >&2; exit 1; }

staff_login() { # email password: prints a staff access token
  [[ $(call POST /v1/staff/auth/login "" "{\"email\":\"$1\",\"password\":\"$2\"}") == 200 ]] || fail "sign in as $1"
  field .access_token
}

echo "signing in as $ADMIN_EMAIL"
ADMIN=$(staff_login "$ADMIN_EMAIL" "$ADMIN_PASSWORD")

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

# Cash in each vault, the first time only.
for b in hq br2; do
  manager=$(staff_login "manager.$b@bank.test" "$DEMO_PASSWORD")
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

# customer BRANCH_CODE EMAIL FIRST LAST PHONE NIDA DEPOSIT_SHILLINGS
customer() {
  local b=$1 email=$2 password="correct horse battery staple"
  local branch; branch=$([[ $b == hq ]] && echo $HQ || echo $BR2)
  [[ $(call POST /v1/auth/register "" "{\"email\":\"$email\",\"password\":\"$password\"}") =~ ^(201|409)$ ]] \
    || fail "register $email"
  [[ $(call POST /v1/auth/login "" "{\"email\":\"$email\",\"password\":\"$password\"}") == 200 ]] || fail "sign in as $email"
  local token; token=$(field .access_token)
  if [[ $(call GET /v1/customers/me "$token") == 200 && $(field .status) == active ]]; then
    return # done before
  fi
  [[ $(call POST /v1/customers/me "$token" "{\"first_name\":\"$3\",\"last_name\":\"$4\",\"date_of_birth\":\"1990-05-17\",
    \"gender\":\"female\",\"phone\":\"$5\",\"nida_number\":\"$6\",\"region\":\"Dar es Salaam\",\"district\":\"Ilala\",
    \"street\":\"Samora Avenue\",\"occupation\":\"Trader\",\"home_branch_id\":\"$branch\"}") =~ ^(201|409)$ ]] \
    || fail "profile for $email"
  local id; call GET /v1/customers/me "$token" >/dev/null; id=$(field .id)
  for doc in "national_id api/samples/national-id.pdf" "selfie api/samples/selfie.jpg"; do
    set -- $doc
    curl -s -o /dev/null "$API/v1/customers/me/documents" -H "Authorization: Bearer $token" -F "type=$1" -F "file=@$2"
  done
  call POST /v1/customers/me/kyc/submit "$token" >/dev/null
  local kyc; kyc=$(staff_login "kyc.$b@bank.test" "$DEMO_PASSWORD")
  [[ $(call POST "/v1/staff/customers/$id/kyc/approve" "$kyc" '{"risk_rating":"low"}') == 200 ]] || fail "approve $email"
  call GET /v1/products "$token" >/dev/null
  local savings; savings=$(field '.products[] | select(.code=="SAV-TZS") | .id')
  [[ $(call POST /v1/accounts "$token" "{\"product_id\":\"$savings\"}") == 201 ]] || fail "open an account for $email"
  local account number; account=$(field .id); number=$(field .account_number)
  # The teller takes their first deposit.
  local teller; teller=$(staff_login "teller.$b@bank.test" "$DEMO_PASSWORD")
  call POST /v1/staff/tills "$teller" '{"currency":"TZS"}' >/dev/null # opened, or already open
  [[ $(call POST /v1/staff/cash/deposit "$teller" "{\"account_id\":\"$account\",\"amount\":$(( $7 * 100 ))}") =~ ^20[12]$ ]] \
    || fail "deposit for $email"
  echo "  customer: $email, account $number, TSh $7"
}
echo "customers"
customer hq  amina@example.com  Amina  Juma    +255754000101 19900517000000000101 750000
customer hq  baraka@example.com Baraka Kweka   +255754000102 19900517000000000102 1200000
customer br2 grace@example.com  Grace  Mrema   +255754000103 19900517000000000103 300000

echo "done: sign in to the staff API as manager.hq@bank.test, teller.br2@bank.test, ... with DEMO_STAFF_PASSWORD"
