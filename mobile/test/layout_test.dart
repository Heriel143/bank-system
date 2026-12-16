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
        await visit(tester, 'confirm-send', 'Send: receipt');
        await visit(tester, 'done', 'back Home');

        await visit(tester, 'home-recipients', 'Recipients');
        await back(tester);
        await visit(tester, 'home-loan', 'Loan detail, overdue');
        await visit(tester, 'pay-overdue', 'Repay');
        await back(tester);
        await back(tester);

        await visit(tester, 'tab-pay', 'Pay');
        await visit(tester, 'tab-loans', 'Loans');
        await visit(tester, 'borrow', 'Calculator');
        await back(tester);
        await visit(tester, 'tab-statement', 'Statement');
        await visit(tester, 'tab-profile', 'Profile');
        await tester.drag(find.byType(Scrollable).last, const Offset(0, -2000));
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull, reason: 'Profile, scrolled');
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
