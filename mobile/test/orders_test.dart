import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/screens/pay_screens.dart' show firstRun;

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
    final f = find.byKey(Key(key));
    await tester.ensureVisible(f.first);
    await tester.pumpAndSettle();
    await tester.tap(f.first);
    await tester.pumpAndSettle();
  }

  Future<void> openOrders(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    await tap(tester, 'pay-tile-standing');
  }

  StandingOrder order({OrderStatus status = OrderStatus.active, int failures = 0, List<OrderRun> runs = const []}) =>
      StandingOrder(
        id: 'so9',
        fromAccountId: 'acc1',
        fromAccountNumber: '0010000000017',
        kind: OrderKind.transfer,
        target: grace,
        payeeName: 'Grace M.',
        amount: 5000000,
        currency: 'TZS',
        note: 'Rent',
        monthly: true,
        day: 25,
        startDate: DateTime(2026, 12, 25),
        nextRun: DateTime(2027, 1, 25),
        status: status,
        failures: failures,
        runs: runs,
      );

  test('the first payment: on or after the start, as the server counts', () {
    final thu = DateTime(2026, 12, 17); // a Thursday
    expect(firstRun(monthly: true, day: 25, start: thu), DateTime(2026, 12, 25));
    expect(firstRun(monthly: true, day: 17, start: thu), thu);
    expect(firstRun(monthly: true, day: 5, start: thu), DateTime(2027, 1, 5));
    expect(firstRun(monthly: false, day: 4, start: thu), thu);
    expect(firstRun(monthly: false, day: 5, start: thu), DateTime(2026, 12, 18));
    expect(firstRun(monthly: false, day: 1, start: thu), DateTime(2026, 12, 21));
  });

  testWidgets('none yet: says what they are for', (tester) async {
    await openOrders(tester, aminaBank());
    expect(find.textContaining('No standing orders yet'), findsOneWidget);
  });

  testWidgets('monthly rent to a BOT account: the name, the schedule, then the PIN once', (tester) async {
    final api = aminaBank();
    await openOrders(tester, api);
    await tap(tester, 'order-new');
    await tester.enterText(find.byKey(const Key('order-number')), grace);
    await tap(tester, 'check-name');
    expect(find.text('Grace M. · account holder at BOT'), findsWidgets);
    await tester.enterText(find.byKey(const Key('amount')), '50,000');
    await tester.pumpAndSettle();
    await tap(tester, 'order-day');
    await tester.tap(find.text('25th').last);
    await tester.pumpAndSettle();
    expect(find.textContaining('Every month on the 25th, from'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('order-note')), 'Rent');
    await tap(tester, 'order-save');
    expect(api.newOrders, isEmpty, reason: 'nothing is set up before the PIN');
    // One "To": the payee, then their account number.
    expect(find.text('To'), findsOneWidget);
    expect(find.text('Account number'), findsWidgets);
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);

    final made = api.newOrders.single.order;
    expect(
      (made.kind, made.toAccountNumber, made.amount, made.monthly, made.day, made.note),
      (OrderKind.transfer, grace, 5000000, true, 25, 'Rent'),
    );
    // Straight to the order.
    expect(find.byKey(const Key('order-amount')), findsOneWidget);
    expect(find.text('TSh 50,000.00'), findsWidgets);
    expect(find.text('Active'), findsOneWidget);
  });

  testWidgets('weekly to M-Pesa: the day by name', (tester) async {
    final api = aminaBank();
    await openOrders(tester, api);
    await tap(tester, 'order-new');
    await tap(tester, 'order-kind-tips');
    await tap(tester, 'inst-MPESA');
    await tester.enterText(find.byKey(const Key('order-number')), '0712 345 678');
    await tap(tester, 'check-name');
    expect(api.calls, contains('lookupTips:MPESA:+255712345678'));
    await tester.enterText(find.byKey(const Key('amount')), '10,000');
    await tester.pumpAndSettle();
    await tap(tester, 'order-weekly');
    await tap(tester, 'order-weekday-5');
    expect(find.textContaining('Every Friday'), findsOneWidget);
    await tap(tester, 'order-save');
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
    final made = api.newOrders.single.order;
    expect(
      (made.kind, made.institution, made.account, made.monthly, made.day),
      (OrderKind.tips, 'MPESA', '255712345678', false, 5),
    );
  });

  testWidgets('the name comes first: no order without it', (tester) async {
    final api = aminaBank();
    await openOrders(tester, api);
    await tap(tester, 'order-new');
    await tester.enterText(find.byKey(const Key('order-number')), '0010000009999');
    await tap(tester, 'order-save');
    expect(find.text('No account in Kilele Bank has this number'), findsOneWidget);
    expect(find.byKey(const Key('confirm-sheet')), findsNothing);
  });

  testWidgets('twenty already: said in words', (tester) async {
    final api = aminaBank()
      ..nextOrderError = const ApiException(code: 'too_many_orders', message: 'too many', status: 422);
    await openOrders(tester, api);
    await tap(tester, 'order-new');
    await tester.enterText(find.byKey(const Key('order-number')), grace);
    await tap(tester, 'check-name');
    await tester.enterText(find.byKey(const Key('amount')), '5,000');
    await tester.pumpAndSettle();
    await tap(tester, 'order-save');
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
    expect(find.text('You have 20 standing orders already. Cancel one first.'), findsOneWidget);
  });

  testWidgets('paused after three failures: why, the runs, then resumed and cancelled', (tester) async {
    final api = aminaBank()
      ..orderList.add(
        order(
          status: OrderStatus.paused,
          failures: 3,
          runs: [OrderRun(date: DateTime(2026, 12, 25), result: 'failed', reason: 'insufficient_funds')],
        ),
      );
    await openOrders(tester, api);
    expect(find.text('Paused'), findsOneWidget);
    await tap(tester, 'order-so9');
    expect(find.byKey(const Key('order-paused-note')), findsOneWidget);
    expect(find.text("Didn't go"), findsOneWidget);
    expect(find.text('Every month on the 25th'), findsOneWidget);

    await tap(tester, 'order-toggle');
    expect(api.calls, contains('orderStatus:so9:active'));
    expect(find.text('Active'), findsOneWidget);

    await tap(tester, 'order-cancel');
    await tap(tester, 'order-cancel-yes');
    expect(api.calls, contains('cancelOrder:so9'));
    expect(find.text('Cancelled'), findsOneWidget);
    expect(find.byKey(const Key('order-toggle')), findsNothing);
  });
}
