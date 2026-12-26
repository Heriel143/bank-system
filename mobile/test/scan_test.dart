import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/util/tanqr.dart';

import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';
import 'tanqr_test.dart' show staticCode, withCrc;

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

  Future<void> openScan(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    await tap(tester, 'scan-qr');
  }

  testWidgets('no camera: says so, and a pasted code still works', (tester) async {
    final api = aminaBank();
    await openScan(tester, api);
    expect(find.byKey(const Key('scan-no-camera')), findsOneWidget);
    await tester.enterText(find.byKey(const Key('scan-paste')), staticCode);
    await tap(tester, 'scan-use');
    // The merchant is looked up at once; the customer types the amount.
    expect(api.calls, contains('lookupBiller:MERCHANT:123456'));
    expect(find.byKey(const Key('payee-name')), findsOneWidget);
    expect(find.byKey(const Key('amount')), findsOneWidget);
    expect(find.byKey(const Key('bill-amount-fixed')), findsNothing);
  });

  testWidgets('a set amount: locked, and paid as set', (tester) async {
    final api = aminaBank();
    await openScan(tester, api);
    final code = withCrc(
      '00020101021226320018tz.co.bot.merchant0106654321520458125303834540535000'
      '5802TZ5920Kariakoo Electronics6013Dar es Salaam6304',
    );
    expect(parseTanqr(code), isNotNull);
    await tester.enterText(find.byKey(const Key('scan-paste')), code);
    await tap(tester, 'scan-use');
    expect(find.byKey(const Key('bill-amount-fixed')), findsOneWidget);
    expect(find.byKey(const Key('amount')), findsNothing);
    final merchant = tester.widget<EditableText>(
      find.descendant(of: find.byKey(const Key('bill-reference')), matching: find.byType(EditableText)),
    );
    expect(merchant.readOnly, isTrue, reason: "the code's merchant, not another");
    expect(find.text('TSh 35,000.00'), findsWidgets);
    await tap(tester, 'pay-biller');
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
    final p = api.pays.single;
    expect((p.kind, p.target, p.reference, p.amount), ('biller', 'MERCHANT', '654321', 3500000));
  });

  testWidgets('not a BOT merchant code: said, and nothing opens', (tester) async {
    final api = aminaBank();
    await openScan(tester, api);
    await tester.enterText(find.byKey(const Key('scan-paste')), 'https://example.com/pay');
    await tap(tester, 'scan-use');
    expect(find.text("This isn't a BOT merchant code."), findsOneWidget);
    expect(api.calls.where((c) => c.startsWith('lookupBiller')), isEmpty);
  });
}
