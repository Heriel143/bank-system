import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/models.dart';

import 'money_test.dart' show aminaBank, grace;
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

  String textOf(WidgetTester tester, String key) => tester.widget<Text>(find.byKey(Key(key))).data!;

  testWidgets('the keypad types the amount; what is left after updates; the receipt has a reference', (tester) async {
    final api = aminaBank();
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-send');
    await tester.enterText(find.byKey(const Key('to-number')), grace);

    expect(textOf(tester, 'left-after'), 'Left after: TSh 5,000,000.00');
    for (final k in ['2', '5', '0', '0', '0']) {
      await tester.tap(find.byKey(Key('key-$k')));
    }
    await tester.pump();
    expect(find.text('25000'), findsOneWidget); // in the amount field
    // TSh 25,000 and the TSh 1,000 fee.
    expect(textOf(tester, 'left-after'), 'Left after: TSh 4,974,000.00');
    await tap(tester, 'quick-5000000');
    expect(textOf(tester, 'left-after'), 'Left after: TSh 4,949,000.00');

    await tap(tester, 'continue');
    expect(textOf(tester, 'total'), 'TSh 51,000.00');
    expect(textOf(tester, 'confirm-left'), 'TSh 4,949,000.00');

    // Two quick taps send once.
    await tester.tap(find.byKey(const Key('confirm-send')));
    await tester.tap(find.byKey(const Key('confirm-send')), warnIfMissed: false);
    await tester.pumpAndSettle();
    await confirmPinIfAsked(tester);
    expect(api.sends, hasLength(1));
    expect(api.sends.single.request.amount, 5000000);
    expect(find.byKey(const Key('transfer-result')), findsOneWidget);
    expect(find.byKey(const Key('receipt-reference')), findsOneWidget);
    expect(textOf(tester, 'result-fee'), 'TSh 1,000.00');

    // Home lists the latest entries again, not what it had before.
    final before = api.historyCalls;
    await tap(tester, 'done');
    expect(api.historyCalls, greaterThan(before));
  });

  testWidgets('recipients: search by name or number; nobody matching says so', (tester) async {
    final api = aminaBank()
      ..beneficiaryList.addAll(const [
        Beneficiary(id: 'ben1', nickname: 'Grace', accountNumber: grace, name: 'Grace M.', currency: 'TZS'),
        Beneficiary(id: 'ben2', nickname: 'Mama', accountNumber: '0020000000040', name: 'Rehema K.', currency: 'TZS'),
      ]);
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-recipients');
    expect(find.byKey(const Key('beneficiary-ben1')), findsOneWidget);
    expect(find.byKey(const Key('beneficiary-ben2')), findsOneWidget);

    await tester.enterText(find.byKey(const Key('search-recipients')), 'rehema');
    await tester.pump();
    expect(find.byKey(const Key('beneficiary-ben1')), findsNothing);
    expect(find.byKey(const Key('beneficiary-ben2')), findsOneWidget);

    await tester.enterText(find.byKey(const Key('search-recipients')), '0032');
    await tester.pump();
    expect(find.byKey(const Key('beneficiary-ben1')), findsOneWidget);

    await tester.enterText(find.byKey(const Key('search-recipients')), 'Zuberi');
    await tester.pump();
    expect(find.byKey(const Key('no-matches')), findsOneWidget);
    expect(find.byKey(const Key('add-recipient')), findsOneWidget);
  });
}
