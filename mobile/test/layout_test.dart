// Every main screen at a phone's size (390×844), in English and Kiswahili,
// light and dark: nothing overflows, nothing throws.
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';

import 'loans_test.dart' show aminaLoan;
import 'money_test.dart' show aminaBank, grace;
import 'support/fake_api.dart';

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(390, 844)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  FakeBankApi richBank() => aminaBank()
    ..loanList.add(aminaLoan())
    ..requestList.addAll([
      MoneyRequest(
        id: 'rq1',
        incoming: true,
        status: RequestStatus.pending,
        amount: 12500000,
        currency: 'TZS',
        note: 'Your share of the wedding contribution for Neema',
        name: 'Grace M.',
        toAccountNumber: grace,
        expiresAt: DateTime(2026, 12, 24),
        createdAt: DateTime(2026, 12, 17),
      ),
      MoneyRequest(
        id: 'rq2',
        incoming: false,
        status: RequestStatus.declined,
        amount: 500000,
        currency: 'TZS',
        name: 'Baraka K.',
        toAccountNumber: '0010000000017',
        expiresAt: DateTime(2026, 12, 24),
        createdAt: DateTime(2026, 12, 17),
      ),
    ])
    ..orderList.add(
      StandingOrder(
        id: 'so1',
        fromAccountId: 'acc1',
        fromAccountNumber: '0010000000017',
        kind: OrderKind.biller,
        target: 'DAWASA',
        targetName: 'DAWASA (Dar es Salaam Water)',
        reference: '12345678',
        payeeName: 'Amina Juma',
        amount: 3500000,
        currency: 'TZS',
        note: 'Water, the flat in Sinza',
        monthly: true,
        day: 28,
        startDate: DateTime(2026, 12, 28),
        endDate: DateTime(2027, 12, 28),
        nextRun: DateTime(2027, 1, 28),
        status: OrderStatus.paused,
        failures: 3,
        runs: [OrderRun(date: DateTime(2026, 12, 28), result: 'failed', reason: 'insufficient_funds')],
      ),
    )
    ..cardList.addAll(const [
      BankCard(
        id: 'cv1',
        accountId: 'acc1',
        kind: CardKind.virtual,
        last4: '4821',
        expMonth: 11,
        expYear: 2029,
        name: 'AMINA J.',
        status: CardStatus.active,
      ),
      BankCard(
        id: 'cp1',
        accountId: 'acc1',
        kind: CardKind.physical,
        last4: '7703',
        expMonth: 11,
        expYear: 2030,
        name: 'AMINA J.',
        status: CardStatus.ready,
        branch: 'Main Branch',
        fee: 500000,
      ),
    ])
    ..cardSpent = 6450000
    ..cardActivity['cv1'] = [
      CardPayment(
        id: 'cpy1',
        merchant: 'Zanzi Online Store',
        amount: 6450000,
        status: CardPaymentStatus.held,
        createdAt: DateTime(2026, 12, 17, 10),
      ),
      CardPayment(
        id: 'cpy2',
        merchant: 'Safari Gear Ltd',
        country: 'KE',
        amount: 2563000,
        shopAmount: 1000,
        shopCurrency: 'USD',
        status: CardPaymentStatus.declined,
        reason: 'abroad_off',
        createdAt: DateTime(2026, 12, 17, 9),
      ),
    ]
    ..beneficiaryList.add(
      const Beneficiary(id: 'ben1', nickname: 'Grace', accountNumber: grace, name: 'Grace M.', currency: 'TZS'),
    )
    ..statementToReturn = Statement(
      accountNumber: '0010000000017',
      customerName: 'Amina Juma',
      productName: 'Akiba Savings',
      branchName: 'Main Branch',
      currency: 'TZS',
      month: '',
      opening: 0,
      moneyIn: 75000000,
      moneyOut: 2600000,
      closing: 72400000,
      lines: [
        StatementLine(
          description: 'Cash deposit at Main Branch',
          amount: 75000000,
          balance: 75000000,
          at: DateTime.utc(2026, 12, 3, 17),
        ),
        StatementLine(
          description: 'Transfer to 0010000000025: Rent share for the month of December',
          amount: -2600000,
          balance: 72400000,
          at: DateTime.utc(2026, 12, 4, 6),
        ),
      ],
    );

  /// Scrolls the screen's main list until [key] is built and on screen.
  Future<void> reach(WidgetTester tester, String key) async {
    final f = find.byKey(Key(key));
    if (f.evaluate().isEmpty) {
      await tester.scrollUntilVisible(
        f,
        200,
        scrollable: find.byWidgetPredicate((w) => w is Scrollable && w.axisDirection == AxisDirection.down).last,
      );
    }
    await tester.ensureVisible(f.first);
    await tester.pumpAndSettle();
  }

  /// Taps [key], settles, and checks the screen drew cleanly.
  Future<void> visit(WidgetTester tester, String key, String where) async {
    await reach(tester, key);
    await tester.tap(find.byKey(Key(key)).first);
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull, reason: where);
  }

  // Not pageBack(): it looks for the English tooltip, "Back".
  Future<void> back(WidgetTester tester) async {
    await tester.tap(find.byType(BackButton).first);
    await tester.pumpAndSettle();
  }

  for (final (lang, mode) in [('en', 'light'), ('sw', 'light'), ('sw', 'dark'), ('en', 'dark')]) {
    group('$lang, $mode', () {
      MemoryStore store() => MemoryStore({'locale': lang, 'theme_mode': mode});

      testWidgets('every tab, and the screens behind them', (tester) async {
        await tester.pumpWidget(testApp(richBank(), store: store()));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'Home');
        final ctx = tester.element(find.byKey(const Key('home-send')));
        expect(Theme.of(ctx).brightness, mode == 'dark' ? Brightness.dark : Brightness.light);

        await visit(tester, 'home-account', 'My accounts');
        await back(tester);
        await visit(tester, 'home-send', 'Send');
        await tester.enterText(find.byKey(const Key('to-number')), grace);
        await reach(tester, 'quick-1000000');
        await tester.tap(find.byKey(const Key('quick-1000000')));
        await tester.pumpAndSettle();
        await visit(tester, 'continue', 'Send: confirm');
        await visit(tester, 'confirm-send', 'Send: the PIN');
        await confirmPinIfAsked(tester);
        expect(tester.takeException(), isNull, reason: 'Send: receipt');
        await visit(tester, 'done', 'back Home');

        await visit(tester, 'home-recipients', 'Recipients');
        await back(tester);
        await visit(tester, 'home-loan', 'Loan detail, overdue');
        await visit(tester, 'pay-overdue', 'Repay');
        await back(tester);
        await back(tester);

        await visit(tester, 'tab-pay', 'Pay');
        await visit(tester, 'scan-qr', 'Scan QR');
        await back(tester);
        for (final (tile, where) in [
          ('pay-tile-wallet', 'Pay: phone wallet'),
          ('pay-tile-banks', 'Pay: another bank'),
          ('pay-tile-gepg', 'Pay: GePG'),
          ('pay-tile-luku', 'Pay: LUKU'),
          ('pay-tile-water', 'Pay: water billers'),
          ('pay-tile-limits', 'Limits'),
          ('pay-tile-agents', 'Agents and ATMs'),
          ('pay-payments', 'Payments'),
        ]) {
          await visit(tester, tile, where);
          await back(tester);
        }
        await visit(tester, 'pay-tile-request', 'Requests');
        await visit(tester, 'request-rq1', 'A request asked of you');
        await back(tester);
        await visit(tester, 'request-new', 'Ask for money');
        await back(tester);
        await back(tester);
        await visit(tester, 'pay-tile-standing', 'Standing orders');
        await visit(tester, 'order-so1', 'A standing order');
        await back(tester);
        await visit(tester, 'order-new', 'New standing order');
        await tester.drag(find.byType(Scrollable).last, const Offset(0, -2000));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'New standing order, scrolled');
        await back(tester);
        await back(tester);
        await visit(tester, 'pay-tile-withdraw', 'Withdraw');
        await visit(tester, 'withdraw-get', 'Withdraw: confirm');
        await visit(tester, 'confirm-button', 'Withdraw: the PIN');
        await confirmPinIfAsked(tester);
        expect(find.byKey(const Key('withdraw-code')), findsOneWidget, reason: 'Withdraw: the code');
        expect(tester.takeException(), isNull, reason: 'Withdraw: the code');
        await back(tester);
        await visit(tester, 'tab-loans', 'Loans');
        await visit(tester, 'borrow', 'Calculator');
        await back(tester);
        await visit(tester, 'tab-statement', 'Statement');
        await visit(tester, 'tab-profile', 'Profile');
        await visit(tester, 'profile-cards', 'Cards: virtual');
        await reach(tester, 'card-payment-cpy2');
        expect(tester.takeException(), isNull, reason: 'Cards: activity');
        await tester.drag(find.byType(Scrollable).last, const Offset(0, 2000));
        await tester.pumpAndSettle();
        await visit(tester, 'card-kind-physical', 'Cards: physical, ready');
        await visit(tester, 'card-activate', 'Switch a card on');
        await back(tester);
        await visit(tester, 'card-new', 'New card');
        await back(tester);
        await back(tester);
        await tester.drag(find.byType(Scrollable).last, const Offset(0, -2000));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'Profile, scrolled');
      });

      testWidgets('on a trusted phone: the PIN, the bell, and Security', (tester) async {
        final now = DateTime.now();
        final api = richBank()
          ..device = const TrustedDevice(id: 'd1', firstName: 'Amina', lastName: 'Juma')
          ..biometric = true
          ..phoneList.add(
            TrustedPhone(
              id: 'p2',
              name: 'BOT on iPhone',
              createdAt: DateTime(2026, 11),
              lastUsedAt: DateTime(2026, 12, 1, 9, 2),
            ),
          )
          ..noticeList.addAll([
            Notice(
              id: 'n1',
              kind: NoticeKind.money,
              title: 'Money in from Grace M.',
              body: 'TSh 25,000 to Akiba Savings. Balance TSh 5,025,000.',
              titleSw: 'Pesa kutoka kwa Grace M.',
              bodySw: 'TSh 25,000 kwenda Akiba Savings. Salio TSh 5,025,000.',
              at: now,
            ),
            Notice(
              id: 'n2',
              kind: NoticeKind.loans,
              title: 'Instalment in 3 days',
              body: 'TSh 91,680 for your Salary Advance loan, due 20 Dec.',
              titleSw: 'Rejesho baada ya siku 3',
              bodySw: 'TSh 91,680 kwa mkopo wako wa Salary Advance, tarehe 20 Des.',
              at: now.subtract(const Duration(days: 1)),
            ),
            Notice(
              id: 'n3',
              kind: NoticeKind.security,
              title: 'New sign-in',
              body: 'BOT on Android, 1 Dec 09:02. Not you? Forget it in Profile.',
              titleSw: 'Kuingia kupya',
              bodySw: 'BOT on Android, 1 Des 09:02. Si wewe? Isahau kwenye Wasifu.',
              at: now.subtract(const Duration(days: 30)),
            ),
          ]);
        api.finger.matches = false; // the PIN after all
        await tester.pumpWidget(testApp(api, store: store()));
        await tester.pumpAndSettle();
        expect(find.byKey(const Key('fingerprint-sign-in')), findsOneWidget);
        expect(tester.takeException(), isNull, reason: 'Karibu tena, with the fingerprint');
        await typePin(tester, api.pin);
        expect(tester.takeException(), isNull, reason: 'Home, with the bell');

        await visit(tester, 'bell', 'Notifications');
        await visit(tester, 'filter-security', 'Notifications: Security');
        await back(tester);

        await visit(tester, 'home-send', 'Send');
        await tester.enterText(find.byKey(const Key('to-number')), grace);
        await reach(tester, 'quick-1000000');
        await tester.tap(find.byKey(const Key('quick-1000000')));
        await tester.pumpAndSettle();
        await visit(tester, 'continue', 'Send: confirm');
        await visit(tester, 'confirm-send', 'the PIN sheet');
        expect(find.byKey(const Key('confirm-pin')), findsOneWidget);
        await typePin(tester, '9999');
        expect(tester.takeException(), isNull, reason: 'the PIN sheet, a wrong PIN');
        await typePin(tester, api.pin);
        await visit(tester, 'done', 'back Home');

        await visit(tester, 'tab-profile', 'Profile');
        await visit(tester, 'profile-security', 'PIN and phones');
        await visit(tester, 'change-pin', 'Change PIN');
        expect(find.byKey(const Key('confirm-pin')), findsOneWidget);
      });

      testWidgets('Support: an answer with every kind of card, then a person', (tester) async {
        final api = richBank();
        final cards = [
          const ChatCard(kind: 'loan', id: 'ln1', data: supportLoanJson),
          const ChatCard(
            kind: 'card',
            id: 'cv1',
            data: {'id': 'cv1', 'last4': '4821', 'name': 'AMINA J.', 'status': 'active', 'frozen': true},
          ),
          ChatCard(
            kind: 'payment',
            id: 'p1',
            data: {
              'id': 'p1',
              'kind': 'gepg',
              'amount': 4500000,
              'currency': 'TZS',
              'target_name': 'Tanzania Revenue Authority, a very long payee name',
              'status': 'sent',
              'created_at': '2026-12-20T08:00:00Z',
            },
          ),
          const ChatCard(
            kind: 'transaction',
            id: '41',
            data: {
              'id': 41,
              'account_id': 'acc1',
              'description': 'Loan repayment LN0000001, instalment 1 of 12',
              'direction': 'debit',
              'amount': 18336000,
              'currency': 'TZS',
              'at': '2026-12-04T05:00:00Z',
            },
          ),
          const ChatCard(
            kind: 'account',
            id: 'acc1',
            data: {'id': 'acc1', 'account_number': '0010000000017', 'balance': 500000000, 'currency': 'TZS'},
          ),
        ];
        api.chatReplies.add([
          const ChatStatus('Looking at your payments…'),
          const ChatDelta('Here is what I found, with a long enough answer to wrap over a few lines.'),
          ChatDone(
            ChatMessage(
              id: 'a1',
              role: ChatRole.assistant,
              text: 'Here is what I found, with a long enough answer to wrap over a few lines.',
              at: DateTime(2026, 12, 26),
              cards: cards,
              actions: const [
                ChatAction(kind: 'open_loan', target: 'ln1'),
                ChatAction(kind: 'freeze_card', target: 'cv1'),
                ChatAction(kind: 'talk_to_person'),
              ],
            ),
          ),
        ]);
        await tester.pumpWidget(testApp(api, store: store()));
        await tester.pumpAndSettle();
        await visit(tester, 'tab-profile', 'Profile');
        await visit(tester, 'profile-support', 'Support');
        await tester.enterText(find.byKey(const Key('support-input')), 'What happened on 4 Dec?');
        await visit(tester, 'support-send', 'Support: an answer');
        expect(find.byKey(const Key('support-card-payment-p1')), findsOneWidget);
        await visit(tester, 'support-person', 'Support: with a person');
        api.staffReply('Hello Amina, I have looked at it: that was your first loan instalment.');
        await tester.pump(const Duration(seconds: 21));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'Support: a reply');
        expect(find.byKey(const Key('support-staff-name')), findsOneWidget);
      });

      testWidgets('Welcome, and the phone check', (tester) async {
        await tester.pumpWidget(testApp(FakeBankApi(), store: store()));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'Welcome');
        await visit(tester, 'have-account', 'Phone check');
      });

      testWidgets('offline: says so, and Try again loads', (tester) async {
        final api = richBank()..nextAccountsError = const ApiException(code: ApiException.network, message: 'x');
        await tester.pumpWidget(testApp(api, store: store()));
        await tester.pumpAndSettle();
        expect(find.byKey(const Key('offline')), findsOneWidget);
        expect(tester.takeException(), isNull);
        await visit(tester, 'retry', 'loaded');
        expect(find.byKey(const Key('home-send')), findsOneWidget);
      });
    });
  }
}

const supportLoanJson = <String, dynamic>{
  'id': 'ln1',
  'number': 'LN0000001',
  'status': 'active',
  'principal': 100000000,
  'instalment': 9167999,
  'days_in_arrears': 12,
  'overdue': 9351359,
  'product': {'id': 'lp1', 'name': 'Salary Loan', 'currency': 'TZS'},
  'next_due': {'number': 1, 'due_date': '2027-01-04', 'payment': 9351359, 'status': 'overdue'},
};
