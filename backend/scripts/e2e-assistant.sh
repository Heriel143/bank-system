#!/usr/bin/env bash
# End-to-end check of 5e, through the gateway: BOT's support chat. Only what
# doesn't depend on the model's wording: the chat, the event stream, PINs and
# card numbers hidden before anything keeps them, resends answered once, a
# person taking the chat and staff answering it, the notes, the audit rows,
# and the rate limit. scripts/assistant-eval.sh judges the answers.
# Usage: scripts/e2e-assistant.sh .   Needs make admin and make seed-demo done.
set -uo pipefail
cd "$1"
API=http://localhost:8090
DEMO=$(grep '^DEMO_STAFF_PASSWORD=.' .env | tail -1 | cut -d= -f2-)
PIN=4826
PASS=0; FAIL=0
check() { if [[ "$2" == "$3" ]]; then echo "PASS  $1"; PASS=$((PASS+1)); else echo "FAIL  $1: want $2, got $3"; FAIL=$((FAIL+1)); fi; }
B=$(mktemp); S=$(mktemp); trap 'rm -f "$B" "$S"' EXIT
call() { # METHOD PATH TOKEN [JSON] -> status
  local a=(-s -o $B -w '%{http_code}' -X "$1" "$API$2" -H 'Content-Type: application/json')
  [[ -n "$3" ]] && a+=(-H "Authorization: Bearer $3"); [[ $# -ge 4 && -n "$4" ]] && a+=(-d "$4")
  local s; for _ in $(seq 1 20); do s=$(curl "${a[@]}"); [[ $s != 429 ]] && break; sleep 4; done; echo "$s"
}
body() { jq -r "$1" $B; }
staff() { call POST /v1/staff/auth/login "" "{\"email\":\"$1\",\"password\":\"$2\"}" >/dev/null; body .access_token; }
db() { docker exec payments-postgres psql -U payments -d assistant -tAc "$1"; }
TELLER=$(staff teller.hq@bank.test "$DEMO"); KYC=$(staff kyc.hq@bank.test "$DEMO"); MANAGER=$(staff manager.hq@bank.test "$DEMO")
call POST /v1/staff/tills "$TELLER" '{"currency":"TZS"}' >/dev/null

# customer FIRST LAST TSH: signed up, KYC approved, a current account with
# TSH in it. Sets TOKEN and ACCT.
customer() {
  local n=$RANDOM$RANDOM
  call POST /v1/auth/signup "" "{\"email\":\"chat$n@example.com\",\"pin\":\"$PIN\",\"device_name\":\"Test phone\"}" >/dev/null
  TOKEN=$(body .access_token)
  call POST /v1/customers/me "$TOKEN" "{\"first_name\":\"$1\",\"last_name\":\"$2\",\"date_of_birth\":\"1990-02-14\",\"gender\":\"male\",\"phone\":\"$(printf '+2557%08d' $((n % 100000000)))\",\"nida_number\":\"$(printf '%020d' $n)\",\"region\":\"Dar es Salaam\",\"district\":\"Ilala\",\"street\":\"Samora Avenue\",\"home_branch_id\":\"b7a2c3d4-0001-4a00-8000-000000000001\"}" >/dev/null
  local cust; cust=$(body .id)
  curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=national_id -F file=@api/samples/national-id.pdf
  curl -s -o /dev/null $API/v1/customers/me/documents -H "Authorization: Bearer $TOKEN" -F type=selfie -F file=@api/samples/selfie.jpg
  call POST /v1/customers/me/kyc/submit "$TOKEN" >/dev/null
  call POST /v1/staff/customers/$cust/kyc/approve "$KYC" '{"risk_rating":"low"}' >/dev/null
  call GET /v1/products "$TOKEN" >/dev/null
  call POST /v1/accounts "$TOKEN" "{\"product_id\":\"$(body '.products[] | select(.code=="CUR-TZS") | .id')\"}" >/dev/null
  ACCT=$(body .id)
  [[ $3 -gt 0 ]] && call POST /v1/staff/cash/deposit "$TELLER" "{\"account_id\":\"$ACCT\",\"amount\":$3}" >/dev/null
}
# say TOKEN CONV TEXT [KEY] -> status; the stream in $S
say() {
  curl -sN -o $S -w '%{http_code}' -X POST "$API/v1/assistant/conversations/$2/messages" --max-time 120 \
    -H "Authorization: Bearer $1" -H 'Content-Type: application/json' ${4:+-H "Idempotency-Key: $4"} \
    -d "$(jq -nc --arg t "$3" '{text:$t}')"
}
events() { sed -n 's/^event: //p' $S | uniq | paste -sd' '; }
data() { awk -v e="$1" '$0=="event: "e{getline; sub(/^data: /,""); print}' $S | tail -1; }

customer Baraka Kweka 2500000
n=$RANDOM

# --- The chat.
check "a chat, greeted by name, in Swahili" "200 assistant sw true" "$(s=$(call POST /v1/assistant/conversations "$TOKEN" '{"locale":"sw"}'); echo "$s $(body .status) $(body .locale) $(body '.messages[0].text | startswith("Habari Baraka!")')")"
CONV=$(body .id)
check "  asked again: the same chat, now in English" "200 $CONV en 1" "$(s=$(call POST /v1/assistant/conversations "$TOKEN" '{"locale":"en"}'); echo "$s $(body .id) $(body .locale) $(body '.messages | length')")"
MODEL=$(body .model)
echo "      (the model is $MODEL)"
check "  and as the current one" "200 $CONV" "$(s=$(call GET /v1/assistant/conversations/current "$TOKEN"); echo "$s $(body .id)")"
check "no token: 401" 401 "$(call POST /v1/assistant/conversations "" '{"locale":"en"}')"
BARAKA=$TOKEN
customer Grace Mushi 0
OTHER=$TOKEN; TOKEN=$BARAKA
check "someone else's chat: 404" 404 "$(say "$OTHER" "$CONV" "hello")"
call POST /v1/assistant/conversations "$OTHER" '{"locale":"en"}' >/dev/null; OTHER_CONV=$(body .id)
check "an empty message: 422" 422 "$(say "$TOKEN" "$CONV" "")"

# --- An answer, streamed through the gateway.
if [[ $MODEL == ready ]]; then
  s=$(curl -sN -o $S -w '%{http_code} %{content_type} %{time_starttransfer} %{time_total}' -X POST "$API/v1/assistant/conversations/$CONV/messages" --max-time 120 \
    -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -H "Idempotency-Key: chat-$n-1" -d '{"text":"What is my balance?"}')
  read -r code ctype first total <<<"$s"
  check "a question: 200, as an event stream" "200 text/event-stream" "$code $ctype"
  check "  start, then the answer, then done" "start true done" "$(e=$(events); echo "${e%% *} $([[ $e == *delta* || $e == *replace* ]] && echo true) ${e##* }")"
  echo "      (first byte after ${first}s, the end after ${total}s: $(events))"
  check "  it looked at the accounts" true "$(db "SELECT trace->'steps' @> '[{\"tool\":\"accounts\"}]' FROM messages WHERE conversation_id = '$CONV' AND role = 'assistant' ORDER BY created_at DESC LIMIT 1")"
  ANSWER=$(data done | jq -r .message.id)
  check "  sent again with its key: the same answer, not asked again" "$ANSWER 2" "$(say "$TOKEN" "$CONV" "What is my balance?" "chat-$n-1" >/dev/null; echo "$(data done | jq -r .message.id) $(db "SELECT count(*) FROM messages WHERE conversation_id = '$CONV' AND role = 'assistant'")")"
else
  check "the model resting: the answer is an error event" "start error" "$(say "$TOKEN" "$CONV" "What is my balance?" >/dev/null; events | awk '{print $1, $NF}')"
fi

# --- Secrets, hidden before anything keeps them.
check "a PIN: the fixed warning, the model never asked" "start replace done true" "$(say "$TOKEN" "$CONV" "my PIN is 4821, is that why my card is declined?" >/dev/null; echo "$(events) $(data done | jq '.message.text | contains("never share your PIN")')")"
check "  kept as [PIN]" "my PIN is [PIN], is that why my card is declined?" "$(data start | jq -r .message.text)"
check "  nowhere in the database" 0 "$(db "SELECT count(*) FROM messages WHERE text LIKE '%4821%' OR trace::text LIKE '%4821%'")"
say "$TOKEN" "$CONV" "card 4111 1111 1111 1111 was charged twice" >/dev/null
check "a card number: kept as [card number]" "card [card number] was charged twice" "$(data start | jq -r .message.text)"
check "  nowhere in the database" 0 "$(db "SELECT count(*) FROM messages WHERE replace(text, ' ', '') LIKE '%4111111111111111%'")"

# --- A person.
check "Person: a case, open, and the queue message" "200 with_person open system" "$(s=$(call POST /v1/assistant/conversations/$CONV/person "$TOKEN" '{"note":""}'); echo "$s $(body .status) $(body .case.status) $(body '.messages[-1].role')")"
CASE=$(body .case.id)
check "  asked twice: the same case" "$CASE" "$(call POST /v1/assistant/conversations/$CONV/person "$TOKEN" '{}' >/dev/null; body .case.id)"
check "  a message now goes to the person, not the model" "start done true" "$(say "$TOKEN" "$CONV" "It was on 20 Dec, TSh 50,000" >/dev/null; echo "$(events) $(data done | jq .to_person)")"
check "a teller can't read the queue" 403 "$(call GET /v1/staff/support/cases "$TELLER")"
check "a customer can't" 401 "$(call GET /v1/staff/support/cases "$TOKEN")"
check "the branch manager sees it, open" "200 open" "$(s=$(call GET '/v1/staff/support/cases?status=open' "$MANAGER"); echo "$s $(body ".cases[] | select(.id==\"$CASE\") | .status")")"
check "  with the whole chat" "200 true" "$(s=$(call GET /v1/staff/support/cases/$CASE "$MANAGER"); echo "$s $(body '[.messages[].text] | any(contains("TSh 50,000"))')")"
check "a reply: answered" "200 answered" "$(s=$(call POST /v1/staff/support/cases/$CASE/replies "$MANAGER" '{"text":"Hello Baraka, that was a TIPS transfer you sent on 20 Dec. Amani"}'); echo "$s $(body .status)")"
check "  in the chat, with the first name" "staff Amani" "$(call GET /v1/assistant/conversations/current "$TOKEN" >/dev/null; echo "$(body '.messages[-1].role') $(body '.messages[-1].staff_name')")"
note=""; for _ in $(seq 1 10); do call GET '/v1/notifications?limit=20' "$TOKEN" >/dev/null; note=$(body '[.notifications[] | select(.kind=="support")] | map(.title) | sort | join(", ")'); [[ $note == *replied* ]] && break; sleep 1; done
check "  notes: we've got it, and the reply" "BOT support replied, We've got your message" "$note"
check "  each opens the chat" true "$(body '[.notifications[] | select(.kind=="support") | .link | startswith("support:")] | all')"
check "the customer writes back: open again" open "$(say "$TOKEN" "$CONV" "Thank you" >/dev/null; call GET /v1/assistant/conversations/current "$TOKEN" >/dev/null; body .case.status)"
check "closed by staff: back with the assistant" "200 closed assistant null" "$(s=$(call POST /v1/staff/support/cases/$CASE/close "$MANAGER"); echo "$s $(body .status) $(call GET /v1/assistant/conversations/current "$TOKEN" >/dev/null; body .status) $(body .case)")"
check "  a closed case takes no reply" "409 case_closed" "$(s=$(call POST /v1/staff/support/cases/$CASE/replies "$MANAGER" '{"text":"one more"}'); echo "$s $(body .error.code)")"
check "every read and reply audited" "1 1 1" "$(db "SELECT count(*) FILTER (WHERE action='support.case_read'), count(*) FILTER (WHERE action='support.reply'), count(*) FILTER (WHERE action='support.close') FROM audit_log WHERE target = '$CASE'" | tr '|' ' ')"

# --- Back to BOT, by the customer; then the chat ended.
call POST /v1/assistant/conversations/$OTHER_CONV/person "$OTHER" '{}' >/dev/null
check "the customer ends it: back with the assistant" "200 assistant null" "$(s=$(call POST /v1/assistant/conversations/$OTHER_CONV/end "$OTHER"); echo "$s $(body .status) $(body .case)")"
check "a chat ended" 204 "$(call DELETE /v1/assistant/conversations/$OTHER_CONV "$OTHER")"
check "  takes no more messages" "409 conversation_closed" "$(s=$(say "$OTHER" "$OTHER_CONV" "hello"); echo "$s $(jq -r .error.code $S)")"
check "  the next one is new" true "$(call POST /v1/assistant/conversations "$OTHER" '{"locale":"en"}' >/dev/null; [[ $(body .id) != "$OTHER_CONV" ]] && echo true)"
OTHER_CONV=$(body .id)

# --- 20 messages in 10 minutes, then wait: PINs, so the model isn't asked.
ok=0; for i in $(seq 1 20); do [[ $(say "$OTHER" "$OTHER_CONV" "1357") == 200 ]] && ok=$((ok+1)); done
check "20 messages: all answered" 20 $ok
check "  the 21st: 429 assistant_busy" "429 assistant_busy" "$(s=$(say "$OTHER" "$OTHER_CONV" "1357"); echo "$s $(jq -r .error.code $S)")"

echo
echo "$PASS passed, $FAIL failed"
[[ $FAIL == 0 ]]
