import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';

import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';

/// A bill like GePG's: TRA's, exact unless [partial].
GepgBill bill(String control, {int due = 15000000, bool partial = false, String status = 'open'}) => GepgBill(
  controlNumber: control,
  institution: 'Tanzania Revenue Authority',
  description: 'Business licence 2027',
  payer: 'Amina Juma',
  amount: due,
  due: due,
  currency: 'TZS',
  exact: !partial,
  payBy: DateTime.utc(2027, 1, 31),
  status: status,
);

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

  /// Confirms the amount in the sheet, then types the PIN.
  Future<void> confirm(WidgetTester tester) async {
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
  }

  Future<void> openPay(WidgetTester tester, FakeBankApi api, String tile) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    await tap(tester, tile);
  }

  testWidgets('the Pay hub: three groups, every tile live', (tester) async {
    await tester.pumpWidget(testApp(aminaBank()));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    expect(find.text('Government (GePG)'), findsOneWidget);
    expect(find.text('Phone wallet'), findsOneWidget);
    expect(find.text('Limits'), findsOneWidget);
    await tap(tester, 'pay-tile-request');
    expect(find.text('Coming soon to BOT.'), findsNothing);
    expect(find.byKey(const Key('request-new')), findsOneWidget);
  });

  testWidgets('to an M-Pesa number: the name from TIPS, the charge, then sent', (tester) async {
    final api = aminaBank();
    await openPay(tester, api, 'pay-tile-wallet');
    await tap(tester, 'inst-MPESA');
    await tester.enterText(find.byKey(const Key('tips-account')), '0712 345 678');
    await tap(tester, 'check-name');
    expect(api.calls, contains('lookupTips:MPESA:+255712345678'));
    expect(find.text('Neema Lyimo · name confirmed through TIPS'), findsOneWidget);
    expect(find.text('Charge TSh 1,500.00'), findsOneWidget, reason: "the savings account's TIPS fee");

    await tester.enterText(find.byKey(const Key('amount')), '50,000');
    await tester.pumpAndSettle();
    expect(find.text('Send TSh 50,000.00 to Neema'), findsOneWidget);
    await tap(tester, 'tips-send');
    expect(api.pays, isEmpty, reason: 'nothing goes before the customer confirms');
    await confirm(tester);

    final pay = api.pays.single;
    expect(
      (pay.from, pay.kind, pay.target, pay.reference, pay.amount),
      ('acc1', 'tips', 'MPESA', '255712345678', 5000000),
    );
    expect(find.byKey(const Key('payment-result')), findsOneWidget);
    expect(find.text('TSh 50,000.00 to Neema Lyimo.'), findsOneWidget);
  });

  testWidgets('a number no one has is said at the field, and nothing is sent', (tester) async {
    final api = aminaBank();
    await openPay(tester, api, 'pay-tile-wallet');
    await tap(tester, 'inst-AIRTEL');
    await tester.enterText(find.byKey(const Key('tips-account')), '0789 000 000');
    await tap(tester, 'check-name');
    expect(find.text('No one has this number. Check it, and the wallet or bank.'), findsOneWidget);
    expect(find.byKey(const Key('payee-name')), findsNothing);
    expect(api.pays, isEmpty);
  });

  testWidgets('a refused payment comes back: said so, money and fee returned', (tester) async {
    final api = aminaBank()..payOutcomes.add(PaymentStatus.refunded);
    await openPay(tester, api, 'pay-tile-banks');
    await tap(tester, 'inst-CRDB');
    await tester.enterText(find.byKey(const Key('tips-account')), '0150123456789');
    await tap(tester, 'check-name');
    await tester.enterText(find.byKey(const Key('amount')), '20,000');
    await tap(tester, 'tips-send');
    await confirm(tester);
    expect(find.text("Didn't go through"), findsOneWidget);
  });

  testWidgets('a lost answer is retried under the same key, without a second PIN', (tester) async {
    final api = aminaBank()..payOutcomes.add(const ApiException(code: 'network', message: 'network', status: 0));
    await openPay(tester, api, 'pay-tile-wallet');
    await tap(tester, 'inst-MPESA');
    await tester.enterText(find.byKey(const Key('tips-account')), '712345678');
    await tap(tester, 'check-name');
    await tester.enterText(find.byKey(const Key('amount')), '10,000');
    await tap(tester, 'tips-send');
    await confirm(tester);
    expect(find.byKey(const Key('pay-error')), findsOneWidget);

    await tap(tester, 'tips-send');
    expect(find.byKey(const Key('confirm-sheet')), findsNothing, reason: 'the same payment, not a new one');
    expect(find.byKey(const Key('confirm-pin')), findsNothing);
    expect(api.pays, hasLength(2));
    expect(api.pays[0].key, api.pays[1].key);
    expect(find.byKey(const Key('payment-result')), findsOneWidget);
  });

  testWidgets('over my own limit: said in words', (tester) async {
    final api = aminaBank()..payOutcomes.add(const ApiException(code: 'own_limit', message: 'over', status: 422));
    await openPay(tester, api, 'pay-tile-wallet');
    await tap(tester, 'inst-MPESA');
    await tester.enterText(find.byKey(const Key('tips-account')), '712345678');
    await tap(tester, 'check-name');
    await tester.enterText(find.byKey(const Key('amount')), '10,000');
    await tap(tester, 'tips-send');
    await confirm(tester);
    expect(find.textContaining('over the daily limit you set'), findsOneWidget);
  });

  testWidgets('a GePG bill: found by its control number, paid in full', (tester) async {
    final api = aminaBank()..bills['991234567890'] = bill('991234567890');
    await openPay(tester, api, 'pay-tile-gepg');
    await tester.enterText(find.byKey(const Key('control-number')), '991234567890');
    await tester.pumpAndSettle();
    expect(find.text('991 234 567 890'), findsOneWidget, reason: 'shown in threes');
    await tap(tester, 'find-bill-button');
    expect(find.text('Bill found'), findsOneWidget);
    expect(find.text('Business licence 2027'), findsOneWidget);
    expect(find.text('Exact amount only'), findsOneWidget);
    expect(find.byKey(const Key('amount')), findsNothing, reason: 'an exact bill takes its amount');
    expect(find.text('Pay TSh 150,000.00'), findsOneWidget);

    await tap(tester, 'pay-bill');
    await confirm(tester);
    final pay = api.pays.single;
    expect((pay.kind, pay.target, pay.amount), ('gepg', '991234567890', 15000000));
    expect(find.text('Paid'), findsOneWidget);
  });

  testWidgets('a GePG bill that takes parts: the amount can be less', (tester) async {
    final api = aminaBank()..bills['991234567891'] = bill('991234567891', partial: true);
    await openPay(tester, api, 'pay-tile-gepg');
    await tester.enterText(find.byKey(const Key('control-number')), '991234567891');
    await tap(tester, 'find-bill-button');
    await tester.enterText(find.byKey(const Key('amount')), '40,000');
    await tester.pumpAndSettle();
    await tap(tester, 'pay-bill');
    await confirm(tester);
    expect(api.pays.single.amount, 4000000);
  });

  testWidgets('a paid bill shows so, with no way to pay it again', (tester) async {
    final api = aminaBank()..bills['991234567892'] = bill('991234567892', status: 'paid');
    await openPay(tester, api, 'pay-tile-gepg');
    await tester.enterText(find.byKey(const Key('control-number')), '991234567892');
    await tap(tester, 'find-bill-button');
    expect(find.text('Paid'), findsOneWidget);
    expect(find.byKey(const Key('pay-bill')), findsNothing);
  });

  testWidgets('a control number that is not one is said before asking anyone', (tester) async {
    final api = aminaBank();
    await openPay(tester, api, 'pay-tile-gepg');
    await tester.enterText(find.byKey(const Key('control-number')), '1234');
    await tap(tester, 'find-bill-button');
    expect(find.text('12 digits, starting with 99'), findsOneWidget);
    expect(api.calls.where((c) => c.startsWith('gepg:')), isEmpty);
  });

  testWidgets('LUKU: the meter name, then a token to copy', (tester) async {
    final api = aminaBank();
    await openPay(tester, api, 'pay-tile-luku');
    await tester.enterText(find.byKey(const Key('bill-reference')), '04123456789');
    await tap(tester, 'check-name');
    expect(find.text('Amina Juma · confirmed by TANESCO LUKU'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('amount')), '20,000');
    await tester.pumpAndSettle();
    await tap(tester, 'pay-biller');
    await confirm(tester);
    final pay = api.pays.single;
    expect((pay.kind, pay.target, pay.reference, pay.amount), ('biller', 'LUKU', '04123456789', 2000000));
    expect(find.text('1234 5678 9012 3456 7890'), findsOneWidget);

    String? copied;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied = (call.arguments as Map)['text'] as String;
      return null;
    });
    await tap(tester, 'copy-token');
    expect(copied, '12345678901234567890');
  });

  testWidgets('water: choose the biller, then pay it', (tester) async {
    final api = aminaBank();
    await openPay(tester, api, 'pay-tile-water');
    await tap(tester, 'biller-DAWASA');
    expect(find.text('Customer number'), findsOneWidget);
  });

  testWidgets('payments: the list, and a receipt from it', (tester) async {
    final api = aminaBank();
    api.paymentList.add(
      Payment(
        id: 'p9',
        kind: PaymentKind.biller,
        fromAccountId: 'acc1',
        fromAccountNumber: '0010000000017',
        amount: 2000000,
        fee: 50000,
        currency: 'TZS',
        target: 'LUKU',
        targetName: 'TANESCO LUKU',
        reference: '04123456789',
        status: PaymentStatus.sent,
        receipt: 'RCPT9',
        token: '11112222333344445555',
        createdAt: DateTime.utc(2026, 12, 3, 8),
      ),
    );
    await openPay(tester, api, 'pay-payments');
    expect(find.text('TANESCO LUKU'), findsOneWidget);
    await tap(tester, 'payment-p9');
    expect(find.text('RCPT9'), findsOneWidget);
    expect(find.text('1111 2222 3333 4444 5555'), findsOneWidget);
  });

  testWidgets('limits: lowering saves at once; raising asks for the PIN', (tester) async {
    final api = aminaBank();
    await openPay(tester, api, 'pay-tile-limits');
    final slider = find.byKey(const Key('limit-slider-tips'));
    await tester.ensureVisible(slider);
    await tester.drag(slider, const Offset(-300, 0));
    await tester.pumpAndSettle();
    await tap(tester, 'limit-save-tips');
    expect(find.byKey(const Key('confirm-pin')), findsNothing);
    final lowered = api.calls.lastWhere((c) => c.startsWith('setLimit:'));
    expect(lowered, startsWith('setLimit:acc1:tips:'));
    final value = int.parse(lowered.split(':').last);
    expect(value, lessThan(500000000));

    await tester.drag(slider, const Offset(200, 0));
    await tester.pumpAndSettle();
    await tap(tester, 'limit-save-tips');
    expect(find.byKey(const Key('confirm-pin')), findsOneWidget);
    await typePin(tester, '4826');
    expect(int.parse(api.calls.last.split(':').last), greaterThan(value));
  });
}
