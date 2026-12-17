import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';

import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(1000, 2400)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> tap(WidgetTester tester, String key) async {
    final f = find.byKey(Key(key));
    await tester.ensureVisible(f.first);
    await tester.pumpAndSettle();
    await tester.tap(f.first);
    await tester.pumpAndSettle();
  }

  Future<void> openWithdraw(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    await tap(tester, 'pay-tile-withdraw');
  }

  Future<void> confirm(WidgetTester tester) async {
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
  }

  testWidgets('a code at an agent: 100k by default, the fee, then the code once', (tester) async {
    // Made a minute ago: the countdown is from when it was made.
    final api = aminaBank()..cashNow = DateTime.now().subtract(const Duration(seconds: 61));
    await openWithdraw(tester, api);
    expect(find.text('Charge TSh 1,000.00'), findsOneWidget, reason: "the savings account's cash fee");
    expect(find.text('Get a code for TSh 100,000.00'), findsOneWidget);
    await tap(tester, 'withdraw-get');
    expect(api.calls.where((c) => c.startsWith('withdraw:')), isEmpty, reason: 'nothing is held before the PIN');
    await confirm(tester);

    expect(api.calls, contains('withdraw:acc1:agent:10000000'));
    expect(find.text('Your one-time code for TSh 100,000.00'), findsOneWidget);
    for (final d in '482915'.split('')) {
      expect(find.descendant(of: find.byKey(const Key('withdraw-code')), matching: find.text(d)), findsWidgets);
    }
    expect(find.textContaining('Valid for 28:'), findsOneWidget);
    expect(find.text('Give your phone number and this code'), findsOneWidget);
  });

  testWidgets('paid out at the agent while the code is open: the screen says so', (tester) async {
    final api = aminaBank();
    await openWithdraw(tester, api);
    await tap(tester, 'withdraw-get');
    await confirm(tester);
    expect(find.byKey(const Key('withdraw-code')), findsOneWidget);
    final w = api.withdrawalList.single;
    api.withdrawalList[0] = Withdrawal(
      id: w.id,
      accountId: w.accountId,
      place: w.place,
      amount: w.amount,
      fee: w.fee,
      currency: w.currency,
      status: WithdrawalStatus.used,
      expiresAt: w.expiresAt,
      usedBy: 'Ubungo Bus Stand Agency',
      createdAt: w.createdAt,
    );
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();
    expect(find.text('TSh 100,000.00 paid out'), findsOneWidget);
    expect(find.text('At Ubungo Bus Stand Agency. Count your cash before you leave.'), findsOneWidget);
    expect(find.byKey(const Key('withdraw-code')), findsNothing);
    await tap(tester, 'withdraw-done');
    expect(find.byKey(const Key('withdraw-get')), findsOneWidget);
  });

  testWidgets('cancelled: asks once, then the money is back', (tester) async {
    final api = aminaBank();
    await openWithdraw(tester, api);
    await tap(tester, 'withdraw-chip-2000000');
    await tap(tester, 'withdraw-get');
    await confirm(tester);
    await tap(tester, 'withdraw-cancel');
    expect(find.text('Cancel this code? TSh 21,000.00 goes back to your account.'), findsOneWidget);
    await tap(tester, 'withdraw-cancel-yes');
    expect(api.calls, contains('cancelWithdrawal:w1'));
    expect(find.text('Code cancelled. The money is back in your account.'), findsOneWidget);
    expect(find.byKey(const Key('withdraw-code')), findsNothing);
  });

  testWidgets('at an ATM: other amounts in TSh 10,000 notes, said before asking anyone', (tester) async {
    final api = aminaBank();
    await openWithdraw(tester, api);
    await tap(tester, 'withdraw-atm');
    await tap(tester, 'withdraw-chip-other');
    await tester.enterText(find.byKey(const Key('amount')), '15,000');
    await tester.pumpAndSettle();
    await tap(tester, 'withdraw-get');
    expect(find.text('At an agent, use steps of TSh 1,000; at an ATM, TSh 10,000'), findsOneWidget);
    expect(find.byKey(const Key('confirm-sheet')), findsNothing);

    await tester.enterText(find.byKey(const Key('amount')), '30,000');
    await tester.pumpAndSettle();
    await tap(tester, 'withdraw-get');
    await confirm(tester);
    expect(api.calls, contains('withdraw:acc1:atm:3000000'));
    expect(find.text('Choose Cardless at any BOT ATM'), findsOneWidget);
  });

  testWidgets('three codes waiting: said in words; waiting codes listed, without their code', (tester) async {
    final api = aminaBank()
      ..nextWithdrawalError = const ApiException(code: 'too_many_cash_codes', message: 'too many', status: 422);
    api.withdrawalList.add(
      Withdrawal(
        id: 'w9',
        accountId: 'acc1',
        place: CashPlace.agent,
        amount: 5000000,
        fee: 100000,
        currency: 'TZS',
        status: WithdrawalStatus.open,
        code: '111222',
        expiresAt: DateTime.now().add(const Duration(minutes: 12, seconds: 30)),
        createdAt: DateTime.now(),
      ),
    );
    await openWithdraw(tester, api);
    expect(find.byKey(const Key('waiting-w9')), findsOneWidget);
    expect(find.text('12 min left'), findsOneWidget);
    expect(find.text('111222'), findsNothing);
    await tap(tester, 'withdraw-get');
    await confirm(tester);
    expect(find.text('You have 3 codes waiting already. Use or cancel one first.'), findsOneWidget);

    await tap(tester, 'cancel-w9');
    await tap(tester, 'withdraw-cancel-yes');
    expect(api.calls, contains('cancelWithdrawal:w9'));
    expect(find.byKey(const Key('waiting-w9')), findsNothing);
  });

  testWidgets('agents and ATMs: by region, and searched', (tester) async {
    final api = aminaBank();
    await openWithdraw(tester, api);
    await tap(tester, 'withdraw-agents');
    expect(find.text('Dar es Salaam'), findsOneWidget);
    expect(find.text('Arusha'), findsOneWidget);
    expect(find.text('ATM · Posta'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('agents-search')), 'arusha');
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('agent-AG-005')), findsOneWidget);
    expect(find.byKey(const Key('agent-AG-001')), findsNothing);
    await tester.enterText(find.byKey(const Key('agents-search')), 'mbeya');
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    expect(find.text('No agents or ATMs match.'), findsOneWidget);
  });
}
