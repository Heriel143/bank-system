import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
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
    final f = find.byKey(Key(key));
    await tester.ensureVisible(f.first);
    await tester.pumpAndSettle();
    await tester.tap(f.first);
    await tester.pumpAndSettle();
  }

  Future<void> openRequests(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    await tap(tester, 'pay-tile-request');
  }

  MoneyRequest asked({RequestStatus status = RequestStatus.pending}) => MoneyRequest(
    id: 'rq9',
    incoming: true,
    status: status,
    amount: 2000000,
    currency: 'TZS',
    note: 'Lunch',
    name: 'Grace M.',
    toAccountNumber: grace,
    expiresAt: DateTime.now().add(const Duration(days: 6)),
    createdAt: DateTime.now(),
  );

  FakeBankApi bank() =>
      aminaBank()..recipients[grace] = const Recipient(accountNumber: grace, name: 'Grace M.', currency: 'TZS');

  testWidgets('none yet: says what they are for', (tester) async {
    await openRequests(tester, bank());
    expect(find.textContaining('No requests yet'), findsOneWidget);
  });

  testWidgets('asking: the name first, no PIN, then the request', (tester) async {
    final api = bank();
    await openRequests(tester, api);
    await tap(tester, 'request-new');
    await tester.enterText(find.byKey(const Key('request-number')), grace);
    await tap(tester, 'check-name');
    expect(find.text('Grace M. · account holder at BOT'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('amount')), '20,000');
    await tester.enterText(find.byKey(const Key('request-note')), 'Lunch');
    await tester.pumpAndSettle();
    await tap(tester, 'request-send');
    expect(api.calls, contains('requestMoney:acc1:$grace:2000000:Lunch'));
    expect(find.byKey(const Key('confirm-sheet')), findsNothing);
    expect(find.text('You asked Grace M.'), findsOneWidget);
    expect(find.text('Waiting'), findsOneWidget);

    await tap(tester, 'request-cancel');
    await tap(tester, 'request-cancel-yes');
    expect(api.calls, contains('cancelRequest:rq1'));
    expect(find.text('Cancelled'), findsOneWidget);
    expect(find.byKey(const Key('request-cancel')), findsNothing);
  });

  testWidgets("one's own account: ask someone else", (tester) async {
    final api = bank();
    await openRequests(tester, api);
    await tap(tester, 'request-new');
    await tester.enterText(find.byKey(const Key('request-number')), api.accountsList.first.accountNumber);
    await tap(tester, 'check-name');
    expect(find.text('This account is yours: ask someone else'), findsOneWidget);
  });

  testWidgets('ten waiting already: said in words', (tester) async {
    final api = bank()..nextRequestError = const ApiException(code: 'too_many_requests', message: 'x', status: 422);
    await openRequests(tester, api);
    await tap(tester, 'request-new');
    await tester.enterText(find.byKey(const Key('request-number')), grace);
    await tap(tester, 'check-name');
    await tester.enterText(find.byKey(const Key('amount')), '1,000');
    await tester.pumpAndSettle();
    await tap(tester, 'request-send');
    expect(find.text('You have 10 requests waiting already. Cancel one first.'), findsOneWidget);
  });

  testWidgets('asked of you: paid with the PIN, as asked, naming the request', (tester) async {
    final api = bank()..requestList.add(asked());
    await openRequests(tester, api);
    expect(find.text('Asked of you'), findsOneWidget);
    await tap(tester, 'request-rq9');
    expect(find.text('Grace M. asks you'), findsOneWidget);
    await tap(tester, 'request-pay');
    expect(find.text('To'), findsOneWidget, reason: 'the payee, then their account number');
    expect(find.text('For'), findsOneWidget);
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
    final sent = api.sends.single.request;
    expect((sent.toAccountNumber, sent.amount, sent.note, sent.requestId), (grace, 2000000, 'Lunch', 'rq9'));
    expect(find.text('Grace M. has been paid.'), findsOneWidget);
    expect(find.byKey(const Key('request-pay')), findsNothing);
  });

  testWidgets('asked of you: declined, after asking once', (tester) async {
    final api = bank()..requestList.add(asked());
    await openRequests(tester, api);
    await tap(tester, 'request-rq9');
    await tap(tester, 'request-decline');
    await tap(tester, 'request-decline-yes');
    expect(api.calls, contains('declineRequest:rq9'));
    expect(find.text('Declined'), findsOneWidget);
    expect(api.sends, isEmpty);
  });
}
