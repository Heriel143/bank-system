# BOT: Kilele Bank's customer app

The Flutter app customers use to join the bank and see their money: sign up,
fill in their details, photograph their ID and a selfie, follow their
application, and once approved, open accounts, read their history, send
money, keep saved recipients, see the interest they earn and the fees they
pay, and download monthly statements; borrow: compare loans and what they
cost, apply, follow the application, and repay or pay off; and pay out of the
bank from the Pay tab: other banks and phone wallets over TIPS, government
bills by GePG control number, LUKU, water, TV, airtime and other billers, with
receipts and a payments history, and daily limits they set themselves; take
cash out at an agent or ATM with a one-time code, set up standing orders,
scan a merchant's QR code to pay, and ask other BOT customers for money; and
have debit cards, virtual and physical, from Profile → Cards; and ask BOT
Assistant, or a person at the bank, from Profile → Help and support. In
English and Kiswahili, light and dark.

TIPS, GePG and the billers are simulated by the backend's `rails` service.
`make seed-demo` gives each demo customer a GePG bill; issue more at
<http://localhost:8087/dev/gepg>. Phone wallet numbers ending `000` belong to
no one, and bank accounts ending `999` are closed, to see a payment refused
and refunded. The same page pays out cash codes as an agent would, and draws
merchant QR codes to scan; with no camera, Scan QR takes a pasted code.
Its card section is a shop on the card network: type a card's number (from
Show details) and pay at a till, online, abroad in dollars or at an ATM, then
settle, reverse or refund it there.

The app is called **BOT**; the bank behind it is still Kilele Bank. Its look
follows the BOT design canvas: a sand ground, a peach and lilac glow behind the
one figure that matters, Plus Jakarta Sans (bundled under `assets/fonts/`,
OFL), and a dark floating tab bar with Home, Pay, Loans, Statement and
Profile.

| Welcome | Home | Confirm a transfer | Statement |
|---|---|---|---|
| ![Welcome](docs/screenshots/welcome.png) | ![Home](docs/screenshots/home.png) | ![Confirm](docs/screenshots/confirm.png) | ![Statement](docs/screenshots/statement.png) |
| **Loan calculator** | **PIN, dark, Kiswahili** | **Home, dark, Kiswahili** | |
| ![Loan quote](docs/screenshots/loan-quote.png) | ![PIN](docs/screenshots/pin-dark-sw.png) | ![Home in Kiswahili](docs/screenshots/home-dark-sw.png) | |

Screenshots from the Android emulator (Pixel 7, Android 35) against the local
stack, as the demo customer Baraka.

Flutter 3.44, Material 3, Riverpod, go_router, dio, flutter_secure_storage,
image_picker and share_plus. Money is always an integer number of minor units, formatted
only for display ("TSh 1,250,000.00").

## Run it

The app talks to the gateway of the local stack, on port 8090. Start the
stack and the demo data first, from `backend/`:

```bash
docker compose --profile app up -d --build --wait
```

```bash
make admin && make seed-demo
```

Customers sign in with a 4-digit PIN on a phone BOT trusts. The first time on
a phone, "I already bank with BOT" asks for the name on the account, the
account number and the phone number; BOT sends a 6-digit code by SMS, then
asks for the PIN. The SMS is simulated: it arrives in Mailpit, at
<http://localhost:8025>, addressed to `<phone>@sms.kilele.test`. After that,
the phone opens straight to "Karibu tena" and the PIN. Five wrong PINs, 90
days unused, "Forget this phone" or cleared app data mean the full check
again.

The demo customers (Amina, Baraka and the others `make seed-demo` creates)
share one PIN, `DEMO_CUSTOMER_PIN` in `backend/.env`; the seed makes one if
it's missing and never prints it.

Then, from `mobile/`, pick a target.

**Web** (no extra tools needed). The gateway's CORS allows the staff portal
on `http://localhost:5173` and this app on `http://localhost:5174`
(`GATEWAY_CORS_ORIGINS` in `backend/cmd/gateway/config.go`; the 5174 default
comes with the staff portal's branch, `claude/phase-2b-staff-web-9a0e8e`).
Serve the app on 5174:

```bash
flutter run -d web-server --web-port 5174 --web-hostname localhost
```

and open <http://localhost:5174>. On the web, Camera and Gallery both open the
browser's file picker, and a statement's PDF is an ordinary browser download.
For a release build instead, `flutter build web` and serve `build/web` on
5174 (the `mobile-web` entry in `.claude/launch.json` does that).

**Linux desktop** needs clang, CMake, Ninja, GTK 3 and libsecret (for the
secure storage), for example on Ubuntu:

```bash
sudo apt install clang cmake ninja-build pkg-config libgtk-3-dev libsecret-1-dev
```

```bash
flutter run -d linux
```

Desktop has no camera: documents come from files.

**Android emulator**: see below. The emulator reaches the host's localhost at
`10.0.2.2`, which is the default on Android, and the app allows plain HTTP to
that address only (`android/app/src/main/res/xml/network_security_config.xml`).

```bash
flutter run -d emulator-5554
```

**Another server**: pass the gateway's address at build time.

```bash
flutter run --dart-define=API_URL=https://staging.example.com
```

## Set up an Android emulator

The Android SDK is enough to build an APK only with a JDK, and to run one only
with a virtual device. Once:

1. Install a JDK 17, and tell Flutter where it is if it isn't on your `PATH`:

   ```bash
   sudo apt install openjdk-17-jdk
   ```

   ```bash
   flutter config --jdk-dir /usr/lib/jvm/java-17-openjdk-amd64
   ```

   With Android Studio installed, its bundled JDK works too; for the snap:

   ```bash
   flutter config --jdk-dir /snap/android-studio/current/jbr
   ```

2. Install the command-line tools, a system image and the emulator, with
   Android Studio's SDK Manager or `sdkmanager` (in
   `~/Android/Sdk/cmdline-tools/latest/bin`):

   ```bash
   sdkmanager "cmdline-tools;latest" "platform-tools" "emulator" "system-images;android-35;google_apis;x86_64"
   ```

   ```bash
   flutter doctor --android-licenses
   ```

3. Create a device, and start it. On Linux, the emulator needs KVM: your user
   must be in the `kvm` group (`sudo usermod -aG kvm $USER`, then log in again).

   ```bash
   avdmanager create avd -n kilele -k "system-images;android-35;google_apis;x86_64" -d pixel_7
   ```

   ```bash
   flutter emulators --launch kilele
   ```

4. `flutter devices` should list `emulator-5554`. `flutter doctor` should show
   no Android problems.

The emulator's camera is a simulated scene, good enough to try the document
capture.

## Check it

```bash
flutter analyze
```

```bash
flutter test
```

```bash
flutter build apk --debug
```

CI runs the same, plus `dart format --set-exit-if-changed` (the `mobile` job
in `.github/workflows/ci.yml`). Lines are 120 characters
(`analysis_options.yaml`).

- `test/api_client_test.dart`: the HTTP client against a fake adapter: request
  shapes, error parsing, multipart uploads, paging.
- `test/token_refresh_test.dart`: the refresh interceptor against a fake auth
  server with rotating, single-use refresh tokens.
- `test/validation_test.dart`: the profile rules, and money formatting.
- `test/onboarding_test.dart`: the screens, end to end, on a fake API.
- `test/money_test.dart`: sending money (the fee before confirming, a held
  transfer, refusals, the idempotency key kept for retries), saved
  recipients, interest and fees, and statements, on the fake API.
- `test/money_units_test.dart`: every transfer error code in words, in both
  languages; amounts typed by people; fees; keys; the client's new requests.
- `test/loans_test.dart`: loans on the fake API: the calculator, applying,
  an application's status and cancelling it, arrears, repaying (keys kept
  for retries, new after a refusal) and paying off.
- `test/loans_units_test.dart`: the loan models from the server's JSON, the
  client's loan requests, and every loan error code in words, in both
  languages.
- `test/login_test.dart` and `test/api_login_test.dart`: the PIN, the phone
  check, the code and its resend countdown, wrong PINs, forgot PIN, "Not
  you?", and the HTTP client's side of each.
- `test/theme_test.dart`: every text and ground pair in both themes meets
  WCAG contrast (4.5:1, or 3:1 for large text).
- `test/bot_widgets_test.dart`, `test/shell_test.dart`,
  `test/send_keypad_test.dart` and `test/bot_screens_test.dart`: the BOT
  pieces, the tabs, the keypad and receipt, My accounts, the overdue banner,
  the calculator's sliders and the saved theme.
- `test/layout_test.dart`: every main screen at 390×844 in English and
  Kiswahili, light and dark, with nothing overflowing, and the offline state.

## How it's built

```
lib/
  api/          the HTTP client: models, errors, token store, refresh interceptor
  state/        Riverpod providers: the session, language, theme, fetched data
  screens/      one file per part of the journey; shell.dart holds the tabs
  theme/        the BOT tokens: colours, radii, spacing, light and dark
  widgets/bot/  BOT pieces: glow, frosted cards, big amounts, pills, keypads,
                the confirm sheet, the receipt, the PIN pad, the tab bar
  util/         validation (the server's rules, checked first) and money
  l10n/         app_en.arb and app_sw.arb; Dart is generated on pub get
  router.dart   go_router, redirecting on the session
```

- **Tokens.** The access token (15 minutes) lives in memory; the refresh
  token, in the platform's secure storage. `AuthInterceptor` refreshes before
  a request when the access token is about to expire, and after a 401 retries
  once. Refresh tokens rotate and work once, so concurrent requests share a
  single refresh. A refused refresh token ends the session; a network failure
  doesn't.
- **Signing in.** A trusted phone keeps a device id and secret in secure
  storage, with the customer's name for "Karibu tena". `/v1/auth/pin-login`
  sends them with the PIN; a `device_not_trusted` answer clears them and the
  app goes back to the phone check. Registration takes an email and a PIN.
- **Where a customer lands.** After sign-in, the gate screen reads
  `/v1/customers/me`: no profile → the profile form; `active` → home;
  anything else → the application screen, which explains the status and
  offers what can be done next.
- **Errors.** The API's `{"error": {code, message, fields}}` becomes an
  `ApiException`; field messages are shown under their inputs until the
  customer changes them. The server's messages are in English, so the app
  shows its own words for the stable reasons it knows: `field_codes` (like
  `phone_taken`) and error codes (like `kyc_documents_missing`).
- **Sending money.** Three steps on one screen: the details, a confirmation
  with the recipient's masked name from `/v1/accounts/lookup` and amount +
  fee = total, and the outcome (sent, under review, or on its way). The API
  doesn't state the fee before a transfer, so `lib/util/fees.dart` keeps the
  bank's tariff (free between one's own accounts); the outcome shows the fee
  actually charged. A new `Idempotency-Key` is made when the customer reaches
  the confirmation and kept for every retry of that send: a lost answer can't
  send the money twice. Changing the details makes a new one.
- **Loans.** The calculator asks the server for a quote (instalment,
  interest, fee, what arrives, the schedule); applying sends that quote's
  product, amount and term with the customer's income, purpose and a TZS
  account. Repaying works like sending money: a new `Idempotency-Key` when
  the customer reaches the confirmation, kept for retries while the outcome
  is unknown (no answer, a server fault, `loan_busy`). A definite refusal,
  like `insufficient_funds`, makes the next try a new payment, because the
  server keeps the refused one under its key. Paying off shows the server's
  payoff amount first; if it changed meanwhile (`payoff_amount`), the app
  fetches it again.
- **Files.** A statement's PDF goes through `FileSaver`
  (`lib/util/save_file.dart`): a browser download on the web, the share sheet
  on a phone, from which the customer opens or saves it.
- **Cards.** The app never keeps a card's number. Show details asks for the
  PIN or fingerprint, shows the number, expiry and CVV for 30 seconds, and
  drops them sooner if the app leaves the screen. Freezing and switching
  things off take a tap; unfreezing and switching things on take the PIN.
  A switch is drawn as changed at once and put back if the server says no.
  Card activity lists held payments first, then settled ones, refunds and
  declines with the reason in words.
- **Help and support.** `HttpBankApi.sendChat` reads the answer as
  server-sent events from a streamed Dio response (`lib/api/sse.dart`), so
  the text appears as the model writes it. Cards in the chat are drawn from
  the bank's own JSON with the app's models, never from the model's words;
  its buttons open the app's screens, where anything that changes something
  asks for the PIN as usual. Text that looks like a PIN or card number gets a
  second look before it's sent. While a person has the chat, the screen looks
  for their reply every 20 seconds.
- **Validation.** `lib/util/validation.dart` mirrors the server's rules
  (`backend/internal/auth/service.go`, `backend/internal/core/customers.go`)
  so mistakes show before anything is sent; the server checks again.

## Language

Strings are in `lib/l10n/app_en.arb` and `app_sw.arb`; add a key to both.
The language is chosen with the EN | SW switch on the sign-in screens or in
Profile, and kept between runs, like the Light, Dark or Like the phone choice.
