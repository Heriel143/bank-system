import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/widgets/bot/bot.dart';

import 'loans_test.dart' show aminaLoan;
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
    await tester.tap(find.byKey(Key(key)));
    await tester.pumpAndSettle();
  }

  int homeBalance(WidgetTester tester) => tester
      .widget<BigAmount>(find.descendant(of: find.byKey(const Key('balance')), matching: find.byType(BigAmount)))
      .minor;

  testWidgets('My accounts: the total, and choosing an account changes the figure on Home', (tester) async {
    final api = aminaBank();
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    expect(homeBalance(tester), 500000000, reason: 'the first account by default');

    await tap(tester, 'home-account');
    expect(tester.widget<BigAmount>(find.byKey(const Key('total-TZS'))).minor, 500000000);
    await tap(tester, 'account-acc2');
    expect(homeBalance(tester), 0);
    expect(find.text('0010000000025'), findsOneWidget);
  });

  testWidgets('the balance hides and shows again', (tester) async {
    await tester.pumpWidget(testApp(aminaBank()));
    await tester.pumpAndSettle();
    await tap(tester, 'hide-balance');
    expect(tester.widget<BigAmount>(find.byType(BigAmount)).hidden, isTrue);
    await tap(tester, 'hide-balance');
    expect(tester.widget<BigAmount>(find.byType(BigAmount)).hidden, isFalse);
  });

  testWidgets('an overdue loan: the banner, and Pay overdue opens the repayment with that amount', (tester) async {
    final api = aminaBank()..loanList.add(aminaLoan());
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('home-loan')), findsOneWidget, reason: 'the loan strip on Home');
    await tap(tester, 'home-loan');
    expect(find.byKey(const Key('arrears-warning')), findsOneWidget);
    await tap(tester, 'pay-overdue');
    final field = tester.widget<EditableText>(
      find.descendant(of: find.byKey(const Key('repay-amount')), matching: find.byType(EditableText)),
    );
    expect(field.controller.text, '93,513.59');
  });

  testWidgets('a current loan has no overdue banner or button', (tester) async {
    final api = aminaBank()..loanList.add(aminaLoan(current: true));
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-loan');
    expect(find.byKey(const Key('pay-overdue')), findsNothing);
  });

  testWidgets('the calculator: the sliders set the amount and term the quote is for', (tester) async {
    final api = aminaBank();
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-loans');
    await tap(tester, 'borrow');
    await tap(tester, 'loan-product-LN-SALARY');
    // All the way right: the most the product lends, and its longest term.
    await tester.drag(find.byKey(const Key('loan-amount-slider')), const Offset(2000, 0));
    await tester.drag(find.byKey(const Key('loan-term-lp-salary')), const Offset(2000, 0));
    await tester.pumpAndSettle();
    expect(find.text('10,000,000.00'), findsOneWidget);
    await tap(tester, 'calculate');
    expect(api.quotes.single, startsWith('lp-salary:1000000000:'));
    expect(api.quotes.single, isNot(endsWith(':12')));
  });

  testWidgets('Profile: dark mode is chosen, applied and kept; Like the phone is the default', (tester) async {
    final store = MemoryStore();
    await tester.pumpWidget(testApp(aminaBank(), store: store));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-profile');
    Brightness now() => Theme.of(tester.element(find.byKey(const Key('profile-accounts')))).brightness;
    expect(now(), Brightness.light, reason: 'the test platform is light');

    await tap(tester, 'theme-dark');
    expect(now(), Brightness.dark);
    expect(await store.read('theme_mode'), 'dark');

    // Next run: still dark.
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(testApp(aminaBank(), store: store));
    await tester.pumpAndSettle();
    expect(Theme.of(tester.element(find.byKey(const Key('home-send')))).brightness, Brightness.dark);
  });
}
