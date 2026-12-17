import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/widgets/bot/bot.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';

import 'onboarding_test.dart' show aminaDetails;
import 'support/fake_api.dart';

const savings = Product(
  id: 'p1',
  code: 'SAV-TZS',
  name: 'Akiba Savings',
  type: 'savings',
  currency: 'TZS',
  minBalance: 1000000,
  dailyWithdrawalLimit: 200000000,
  interestRateBps: 300,
);

const current = Product(
  id: 'p2',
  code: 'CUR-TZS',
  name: 'Biashara Current',
  type: 'current',
  currency: 'TZS',
  minBalance: 0,
  dailyWithdrawalLimit: 500000000,
  interestRateBps: 0,
);

const grace = '0020000000032';

/// Amina, approved, with a savings account and a current account, and Grace
/// to pay.
FakeBankApi aminaBank() {
  final api = FakeBankApi()
    ..signedIn = true
    ..customer = const Customer(
      id: 'c1',
      customerNumber: 'CUS0000002',
      details: aminaDetails,
      status: CustomerStatus.active,
    );
  api.accountsList.addAll([
    Account(
      id: 'acc1',
      accountNumber: '0010000000017',
      product: savings,
      currency: 'TZS',
      status: 'active',
      balance: 500000000,
      openedAt: DateTime.utc(2026, 10, 3),
    ),
    Account(
      id: 'acc2',
      accountNumber: '0010000000025',
      product: current,
      currency: 'TZS',
      status: 'active',
      balance: 0,
      openedAt: DateTime.utc(2026, 11, 3),
    ),
  ]);
  api.recipients[grace] = const Recipient(accountNumber: grace, name: 'Grace M.', currency: 'TZS');
  return api;
}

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
    if (key == 'confirm-send') await confirmPinIfAsked(tester);
  }

  String textOf(WidgetTester tester, String key) => tester.widget<Text>(find.byKey(Key(key))).data!;

  /// Opens the app at home, then the send screen, and fills in a transfer
  /// to Grace.
  Future<void> startSend(WidgetTester tester, FakeBankApi api, {String amount = '15,000', String to = grace}) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-send');
    await tester.enterText(find.byKey(const Key('to-number')), to);
    await tester.enterText(find.byKey(const Key('amount')), amount);
    await tester.enterText(find.byKey(const Key('note')), 'Lunch');
    await tap(tester, 'continue');
  }

  testWidgets('sending to someone else: the masked name, amount + fee = total, then sent', (tester) async {
    final api = aminaBank();
    await startSend(tester, api);

    expect(api.calls, contains('lookup:$grace'));
    expect(find.text('Check and confirm'), findsOneWidget);
    expect(textOf(tester, 'recipient-name'), 'Grace M.');
    expect(textOf(tester, 'amount-value'), 'TSh 15,000.00');
    expect(textOf(tester, 'fee'), 'TSh 1,000.00');
    expect(textOf(tester, 'total'), 'TSh 16,000.00');
    expect(find.text('Send TSh 16,000.00'), findsOneWidget);
    expect(api.sends, isEmpty, reason: 'nothing goes before the customer confirms');

    await tap(tester, 'confirm-send');
    final send = api.sends.single;
    expect(send.from, 'acc1');
    expect(send.request.toAccountNumber, grace);
    expect(send.request.amount, 1500000);
    expect(send.request.note, 'Lunch');
    expect(send.key, matches(RegExp(r'^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$')));
    expect(find.text('Money sent'), findsOneWidget);
    expect(find.text('Grace M. has received TSh 15,000.00.'), findsOneWidget);
    expect(textOf(tester, 'result-fee'), 'TSh 1,000.00');
  });

  testWidgets('between my own accounts there is no fee', (tester) async {
    final api = aminaBank();
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-send');
    await tap(tester, 'to-own');
    await tap(tester, 'to-account');
    await tester.tap(find.text('Biashara Current · 0010000000025').last);
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('amount')), '2500.50');
    await tap(tester, 'continue');

    expect(find.text("You're moving money between your own accounts."), findsOneWidget);
    expect(textOf(tester, 'fee'), 'Free');
    expect(textOf(tester, 'total'), 'TSh 2,500.50');
    await tap(tester, 'confirm-send');
    expect(api.sends.single.request.toAccountNumber, '0010000000025');
    expect(api.sends.single.request.amount, 250050);
  });

  testWidgets('a held transfer shows as under review, with why', (tester) async {
    final api = aminaBank()..sendOutcomes.add(TransferStatus.pendingReview);
    await startSend(tester, api, amount: '2,000,000');
    await tap(tester, 'confirm-send');

    expect(find.text('Under review'), findsOneWidget);
    expect(find.textContaining('the bank checks some transfers before they go'), findsOneWidget);
    expect(find.textContaining('Nothing has left your account yet'), findsOneWidget);

    // And in the history.
    await tester.tap(find.text('See transfers'));
    await tester.pumpAndSettle();
    expect(find.text('To Grace M.'), findsOneWidget);
    expect(find.text('Under review'), findsOneWidget);
    expect(find.textContaining('Fee TSh 1,000.00'), findsOneWidget);
  });

  testWidgets('a retry after a lost answer sends the same idempotency key; new details get a new one', (tester) async {
    final api = aminaBank()
      ..sendOutcomes.addAll([
        const ApiException(code: ApiException.network, message: 'timeout'),
        TransferStatus.posted,
      ]);
    await startSend(tester, api);

    await tap(tester, 'confirm-send');
    expect(find.byKey(const Key('send-error')), findsOneWidget);
    expect(find.text("Can't reach the bank. Check your connection and try again."), findsOneWidget);
    expect(find.text('Check and confirm'), findsOneWidget, reason: 'still on the confirmation');

    await tap(tester, 'confirm-send');
    expect(api.sends, hasLength(2));
    expect(api.sends[1].key, api.sends[0].key, reason: 'the same attempt, so the same key');
    expect(find.text('Money sent'), findsOneWidget);

    // A second transfer, even with the same details, is a new attempt.
    await tap(tester, 'done');
    await tap(tester, 'home-send');
    await tester.enterText(find.byKey(const Key('to-number')), grace);
    await tester.enterText(find.byKey(const Key('amount')), '15,000');
    await tap(tester, 'continue');
    await tap(tester, 'confirm-send');
    expect(api.sends, hasLength(3));
    expect(api.sends[2].key, isNot(api.sends[0].key));
  });

  testWidgets('changing the details drops the key', (tester) async {
    final api = aminaBank()..sendOutcomes.add(const ApiException(code: ApiException.network, message: 'timeout'));
    await startSend(tester, api);
    await tap(tester, 'confirm-send');
    await tap(tester, 'change-details');
    await tester.enterText(find.byKey(const Key('amount')), '14,000');
    await tap(tester, 'continue');
    await tap(tester, 'confirm-send');
    expect(api.sends, hasLength(2));
    expect(api.sends[1].key, isNot(api.sends[0].key));
    expect(api.sends[1].request.amount, 1400000);
  });

  testWidgets('a refusal is shown in words on the confirmation', (tester) async {
    final api = aminaBank()
      ..sendOutcomes.add(
        const ApiException(code: 'insufficient_funds', message: 'the account has too little money', status: 422),
      );
    await startSend(tester, api, amount: '9,000,000');
    await tap(tester, 'confirm-send');
    expect(find.text("There isn't enough money in this account for the amount and the fee."), findsOneWidget);
  });

  testWidgets('an unknown number is shown next to the field, and nothing is sent', (tester) async {
    final api = aminaBank();
    await startSend(tester, api, to: '0020000000099');
    expect(find.text('No account in Kilele Bank has this number'), findsOneWidget);
    expect(find.text('Check and confirm'), findsNothing);
    expect(api.sends, isEmpty);
  });

  testWidgets('a field refusal on sending goes back to the form, next to the field', (tester) async {
    final api = aminaBank()
      ..sendOutcomes.add(
        const ApiException(
          code: 'invalid_input',
          message: 'invalid input',
          status: 422,
          fields: {'to_account_number': 'both accounts must be in the same currency'},
          fieldCodes: {'to_account_number': 'currency_mismatch'},
        ),
      );
    await startSend(tester, api);
    await tap(tester, 'confirm-send');
    expect(find.byKey(const Key('to-number')), findsOneWidget);
    expect(find.text('This account is in another currency: both must be the same'), findsOneWidget);
  });

  testWidgets('the form checks the number and the amount before asking the bank', (tester) async {
    final api = aminaBank();
    await startSend(tester, api, to: '12345', amount: '10.001');
    expect(find.text('Enter a 13-digit account number'), findsOneWidget);
    expect(find.text('Enter an amount, like 15,000'), findsOneWidget);
    expect(api.calls.where((c) => c.startsWith('lookup')), isEmpty);
  });

  testWidgets('a saved recipient fills in the number', (tester) async {
    final api = aminaBank()
      ..beneficiaryList.add(
        const Beneficiary(id: 'ben1', nickname: 'Grace', accountNumber: grace, name: 'Grace M.', currency: 'TZS'),
      );
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-send');
    await tap(tester, 'recipient-ben1');
    await tester.enterText(find.byKey(const Key('amount')), '1000');
    await tap(tester, 'continue');
    expect(textOf(tester, 'recipient-name'), 'Grace M.');
  });

  testWidgets('saved recipients: add after a lookup, then remove', (tester) async {
    final api = aminaBank();
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'home-recipients');
    expect(find.textContaining('No saved recipients yet'), findsOneWidget);

    await tap(tester, 'add-recipient');
    await tester.enterText(find.byKey(const Key('recipient-number')), grace);
    await tap(tester, 'look-up');
    expect(textOf(tester, 'found-name'), 'Grace M.');
    expect(find.text('Account holder: Grace M.'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('nickname')), 'Grace (school)');
    await tap(tester, 'save-recipient');
    expect(api.calls, contains('addBeneficiary:$grace:Grace (school)'));
    expect(find.text('Grace (school)'), findsOneWidget);

    // Saving the same account again is refused, in words.
    await tap(tester, 'add-recipient');
    await tester.enterText(find.byKey(const Key('recipient-number')), grace);
    await tap(tester, 'look-up');
    await tap(tester, 'save-recipient');
    expect(find.text('This account is saved already.'), findsOneWidget);
    await tester.pageBack();
    await tester.pumpAndSettle();

    await tap(tester, 'remove-ben1');
    expect(find.text('Remove Grace (school) from your saved recipients?'), findsOneWidget);
    await tap(tester, 'confirm-remove');
    expect(api.calls, contains('deleteBeneficiary:ben1'));
    expect(find.textContaining('No saved recipients yet'), findsOneWidget);
  });

  testWidgets('the account page shows interest earned, the tax withheld, and fees', (tester) async {
    final api = aminaBank();
    api.chargesByAccount['acc1'] = const [
      Charge(id: 'ch1', period: '2026-11', kind: 'interest', gross: 175084, tax: 17508, net: 157576, status: 'posted'),
      Charge(id: 'ch2', period: '2026-10', kind: 'interest', gross: 100000, tax: 10000, net: 90000, status: 'posted'),
      Charge(id: 'ch3', period: '2026-11', kind: 'monthly_fee', gross: 200000, tax: 0, net: 200000, status: 'posted'),
    ];
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('see-all'))); // Home's account: its page
    await tester.pumpAndSettle();

    expect(find.text('Interest and fees'), findsOneWidget);
    expect(textOf(tester, 'interest-net'), 'TSh 2,475.76');
    expect(textOf(tester, 'interest-tax'), 'TSh 275.08');
    expect(find.text('Interest for November 2026'), findsOneWidget);
    expect(find.text('TSh 1,750.84 less TSh 175.08 tax'), findsOneWidget);
    expect(find.text('+TSh 1,575.76'), findsOneWidget);
    expect(find.text('Monthly fee for November 2026'), findsOneWidget);
    expect(find.text('−TSh 2,000.00'), findsOneWidget);
  });

  testWidgets('a statement: the month on screen, and its PDF downloaded', (tester) async {
    final api = aminaBank()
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
            description: 'Transfer to 0010000000025: Rent share',
            amount: -2600000,
            balance: 72400000,
            at: DateTime.utc(2026, 12, 4, 6),
          ),
        ],
      );
    final saver = FakeFileSaver();
    await tester.pumpWidget(testApp(api, saver: saver));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('see-all'))); // Home's account: its page
    await tester.pumpAndSettle();
    await tap(tester, 'account-statement');

    expect(tester.widget<BigAmount>(find.byKey(const Key('closing'))).minor, 72400000);
    expect(textOf(tester, 'money-in'), 'TSh 750,000.00');
    expect(find.text('Cash deposit at Main Branch'), findsOneWidget);
    expect(find.text('−TSh 26,000.00'), findsOneWidget);

    await tap(tester, 'download-pdf');
    final file = saver.saved.single;
    expect(file.contentType, 'application/pdf');
    expect(file.filename, matches(RegExp(r'^statement-0010000000017-\d{4}-\d{2}\.pdf$')));
    expect(file.bytes.take(4), [0x25, 0x50, 0x44, 0x46]);
    expect(find.text('Statement downloaded.'), findsOneWidget);
  });
}
