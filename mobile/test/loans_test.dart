import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/widgets/bot/bot.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/state/providers.dart';

import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';

const salary = FakeBankApi.salaryLoan;

/// An application in [status], for the status screen.
LoanApplication application(
  LoanApplicationStatus status, {
  String recommendReason = '',
  String decisionReason = '',
  String? loanId,
}) => LoanApplication(
  id: 'la9',
  number: 'LA0000009',
  product: salary,
  amount: 100000000,
  termMonths: 12,
  purpose: 'School fees',
  monthlyIncome: 80000000,
  repaymentAccountId: 'acc1',
  instalment: 9167999,
  status: status,
  recommendReason: recommendReason,
  decisionReason: decisionReason,
  loanId: loanId,
  createdAt: DateTime.utc(2026, 12, 1, 9),
);

InstalmentLine line(int n, InstalmentStatus status, {int owed = 9167999, int paid = 0, int penalty = 0}) =>
    InstalmentLine(
      number: n,
      dueDate: DateTime(2027, n, 4),
      principal: 7667999,
      interest: 1500000,
      penalty: penalty,
      payment: 9167999 + penalty,
      paidPrincipal: paid,
      owed: owed,
      status: status,
    );

/// A TSh 1,000,000 salary loan, a month into arrears unless [current].
Loan aminaLoan({bool current = false}) {
  final first = current
      ? line(1, InstalmentStatus.due)
      : line(1, InstalmentStatus.overdue, owed: 9351359, penalty: 183360);
  return Loan(
    id: 'ln1',
    number: 'LN0000001',
    product: salary,
    principal: 100000000,
    fee: 1000000,
    annualRateBps: 1800,
    termMonths: 12,
    instalment: 9167999,
    repaymentAccountId: 'acc1',
    status: LoanStatus.active,
    daysInArrears: current ? 0 : 12,
    classification: 'current',
    outstanding: current ? 100000000 : 101683360,
    principalOutstanding: 100000000,
    overdue: current ? 0 : 9351359,
    nextDue: first,
    schedule: [first, line(2, InstalmentStatus.due), line(3, InstalmentStatus.due)],
  );
}

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(1000, 2800)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> tap(WidgetTester tester, String key) async {
    await tester.ensureVisible(find.byKey(Key(key)));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(Key(key)));
    await tester.pumpAndSettle();
    if (key == 'confirm-repay') await confirmPinIfAsked(tester);
  }

  String textOf(WidgetTester tester, String key) => tester.widget<Text>(find.byKey(Key(key))).data!;

  Future<void> openLoans(WidgetTester tester, FakeBankApi api, {MemoryStore? store}) async {
    await tester.pumpWidget(testApp(api, store: store));
    await tester.pumpAndSettle();
    await tap(tester, 'home-loans');
  }

  /// From the loans screen, the calculator, filled in for a TSh 1,000,000
  /// salary loan over 12 months, and calculated.
  Future<void> quoteSalary(WidgetTester tester) async {
    await tap(tester, 'borrow');
    await tap(tester, 'loan-product-LN-SALARY');
    await tester.enterText(find.byKey(const Key('loan-amount')), '1,000,000');
    await tester.pumpAndSettle();
    await tap(tester, 'calculate');
  }

  group('calculator', () {
    testWidgets('an amount and a term give the instalment, interest, fee, what arrives and the schedule', (
      tester,
    ) async {
      final api = aminaBank();
      await openLoans(tester, api);
      expect(find.byKey(const Key('see-offers')), findsOneWidget, reason: 'no loans yet');
      await quoteSalary(tester);

      expect(api.quotes, ['lp-salary:100000000:12'], reason: '12 months by default');
      final q = FakeBankApi.quoteFor(salary, 100000000, 12);
      expect(textOf(tester, 'quote-instalment'), 'TSh 91,679.99');
      expect(q.instalment, 9167999, reason: 'as the server quotes it');
      expect(textOf(tester, 'quote-fee'), 'TSh 10,000.00');
      expect(textOf(tester, 'quote-net'), 'TSh 990,000.00');
      expect(textOf(tester, 'quote-interest'), isNot('TSh 0.00'));

      await tap(tester, 'quote-schedule');
      expect(find.byKey(const Key('quote-line-1')), findsOneWidget);
      expect(find.byKey(const Key('quote-line-12')), findsOneWidget);
      expect(find.text('Jan 4, 2027'), findsOneWidget);
    });

    testWidgets("an amount outside the product's limits is refused before asking", (tester) async {
      final api = aminaBank();
      await openLoans(tester, api);
      await tap(tester, 'borrow');
      await tap(tester, 'loan-product-LN-SALARY');
      await tester.enterText(find.byKey(const Key('loan-amount')), '50,000');
      await tap(tester, 'calculate');
      expect(find.text('Between TSh 100,000.00 and TSh 10,000,000.00'), findsWidgets);
      expect(api.quotes, isEmpty);
    });

    testWidgets("the server's out_of_range is shown with the limits, next to the field", (tester) async {
      final api = aminaBank();
      await openLoans(tester, api);
      await tap(tester, 'borrow');
      await tap(tester, 'loan-product-LN-SALARY');
      // The server's limits are tighter than the app was told.
      api.loanProductList[1] = const LoanProduct(
        id: 'lp-salary',
        code: 'LN-SALARY',
        name: 'Salary Loan',
        currency: 'TZS',
        annualRateBps: 1800,
        minAmount: 10000000,
        maxAmount: 50000000,
        minTermMonths: 3,
        maxTermMonths: 24,
        processingFeeBps: 100,
      );
      await tester.enterText(find.byKey(const Key('loan-amount')), '1,000,000');
      await tap(tester, 'calculate');
      expect(find.text('Between TSh 100,000.00 and TSh 10,000,000.00'), findsWidgets);
      expect(find.byKey(const Key('quote')), findsNothing);
    });

    testWidgets('changing the amount drops the quote', (tester) async {
      final api = aminaBank();
      await openLoans(tester, api);
      await quoteSalary(tester);
      expect(find.byKey(const Key('quote')), findsOneWidget);
      await tester.enterText(find.byKey(const Key('loan-amount')), '2,000,000');
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('quote')), findsNothing);
      expect(find.byKey(const Key('apply')), findsNothing);
    });
  });

  group('applying', () {
    Future<void> fillApplication(WidgetTester tester, {String income = '800,000'}) async {
      await tap(tester, 'apply');
      expect(textOf(tester, 'apply-amount'), 'TSh 1,000,000.00');
      await tap(tester, 'loan-account');
      await tester.tap(find.text('Akiba Savings · 0010000000017').last);
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('loan-income')), income);
      await tester.enterText(find.byKey(const Key('loan-purpose')), 'School fees');
      await tester.pumpAndSettle();
    }

    testWidgets('sends the quoted loan with income, purpose and a TZS account, then shows its status', (tester) async {
      final api = aminaBank();
      await openLoans(tester, api);
      await quoteSalary(tester);
      await fillApplication(tester);
      expect(find.byKey(const Key('affordability')), findsNothing);
      await tap(tester, 'submit-application');

      final r = api.applications.single;
      expect(r.toJson(), {
        'product_id': 'lp-salary',
        'amount': 100000000,
        'term_months': 12,
        'purpose': 'School fees',
        'monthly_income': 80000000,
        'repayment_account_id': 'acc1',
      });
      expect(find.text('Application LA0000001'), findsOneWidget);
      expect(textOf(tester, 'application-status-body'), contains('A loan officer will look at it soon'));

      // Cancelled before approval.
      await tap(tester, 'cancel-application');
      await tap(tester, 'confirm-cancel');
      expect(api.calls, contains('cancelApplication:la1'));
      expect(textOf(tester, 'application-status-body'), 'You cancelled this application.');
      expect(find.byKey(const Key('cancel-application')), findsNothing);
    });

    testWidgets('an instalment over 40% of income is flagged, not refused', (tester) async {
      final api = aminaBank();
      await openLoans(tester, api);
      await quoteSalary(tester);
      await fillApplication(tester, income: '200,000');
      expect(find.byKey(const Key('affordability')), findsOneWidget);
    });

    testWidgets('only active accounts in the loan currency can repay it', (tester) async {
      final api = aminaBank();
      final frozen = [
        for (final a in api.accountsList)
          Account(
            id: a.id,
            accountNumber: a.accountNumber,
            product: a.product,
            currency: a.currency,
            status: 'frozen',
            balance: a.balance,
            openedAt: a.openedAt,
          ),
      ];
      api.accountsList
        ..clear()
        ..addAll(frozen);
      await openLoans(tester, api);
      await quoteSalary(tester);
      await tap(tester, 'apply');
      expect(find.byKey(const Key('no-loan-account')), findsOneWidget);
      expect(find.byKey(const Key('submit-application')), findsNothing);
    });

    testWidgets("the server's refusals: by field, and in the app's words", (tester) async {
      final api = aminaBank()
        ..applyOutcomes.addAll([
          const ApiException(
            code: 'invalid_input',
            message: 'invalid input',
            status: 422,
            fields: {'monthly_income': 'must be more than zero'},
            fieldCodes: {'monthly_income': 'invalid'},
          ),
          const ApiException(code: 'repayment_account_currency', message: 'server words', status: 422),
        ]);
      await openLoans(tester, api);
      await quoteSalary(tester);
      await fillApplication(tester);
      await tap(tester, 'submit-application');
      expect(find.text('Enter an amount, like 15,000'), findsOneWidget);

      await tester.enterText(find.byKey(const Key('loan-income')), '900,000');
      await tap(tester, 'submit-application');
      expect(find.byKey(const Key('apply-error')), findsOneWidget);
      expect(find.text("Loans are repaid from an account in the loan's currency."), findsOneWidget);
      expect(find.textContaining('server words'), findsNothing);
    });
  });

  group('application status', () {
    testWidgets("a declined application gives the officer's reason, and can't be cancelled", (tester) async {
      final api = aminaBank()
        ..applicationList.add(application(LoanApplicationStatus.declined, recommendReason: 'Income too low'));
      await openLoans(tester, api);
      await tap(tester, 'application-la9');
      expect(find.text('Declined'), findsOneWidget);
      expect(find.text('Reason: Income too low'), findsOneWidget);
      expect(find.byKey(const Key('cancel-application')), findsNothing);
    });

    testWidgets("a rejected one gives the approver's reason", (tester) async {
      final api = aminaBank()
        ..applicationList.add(
          application(LoanApplicationStatus.rejected, recommendReason: 'Payslips fine', decisionReason: 'Over limit'),
        );
      await openLoans(tester, api);
      await tap(tester, 'application-la9');
      expect(find.text('Reason: Over limit'), findsOneWidget);
      expect(find.textContaining('Payslips fine'), findsNothing);
    });

    testWidgets('a recommended one can still be cancelled', (tester) async {
      final api = aminaBank()..applicationList.add(application(LoanApplicationStatus.recommended));
      await openLoans(tester, api);
      await tap(tester, 'application-la9');
      expect(find.text('Recommended'), findsOneWidget);
      expect(find.byKey(const Key('cancel-application')), findsOneWidget);
    });

    testWidgets('an approved one cannot', (tester) async {
      final api = aminaBank()..applicationList.add(application(LoanApplicationStatus.approved));
      await openLoans(tester, api);
      await tap(tester, 'application-la9');
      expect(find.text('Approved'), findsOneWidget);
      expect(find.byKey(const Key('cancel-application')), findsNothing);
    });

    testWidgets('a disbursed application is a loan now: listed as one', (tester) async {
      final api = aminaBank()
        ..applicationList.add(application(LoanApplicationStatus.disbursed, loanId: 'ln1'))
        ..loanList.add(aminaLoan(current: true));
      await openLoans(tester, api);
      expect(find.byKey(const Key('application-la9')), findsNothing);
      expect(find.byKey(const Key('loan-ln1')), findsOneWidget);
      expect(textOf(tester, 'loan-next-ln1'), 'Next instalment: TSh 91,679.99 · Due Jan 4, 2027');
    });
  });

  group('my loan', () {
    testWidgets('arrears: a warning with the days and amount, and the penalty rule', (tester) async {
      final api = aminaBank()..loanList.add(aminaLoan());
      await openLoans(tester, api);
      expect(find.text('12 days late: TSh 93,513.59 is overdue.'), findsWidgets);
      await tap(tester, 'loan-ln1');
      expect(find.byKey(const Key('arrears-warning')), findsOneWidget);
      expect(find.textContaining("After 3 days' grace, a penalty of 2% a month"), findsOneWidget);
      expect(tester.widget<BigAmount>(find.byKey(const Key('loan-outstanding'))).minor, 101683360);
      expect(textOf(tester, 'next-due-amount'), 'TSh 93,513.59');
      expect(find.byKey(const Key('instalment-3')), findsOneWidget);
      expect(find.text('Overdue'), findsOneWidget);
      expect(find.textContaining('Penalty TSh 1,833.60'), findsOneWidget);
    });

    testWidgets('a current loan has no warning', (tester) async {
      final api = aminaBank()..loanList.add(aminaLoan(current: true));
      await openLoans(tester, api);
      await tap(tester, 'loan-ln1');
      expect(find.byKey(const Key('arrears-warning')), findsNothing);
      expect(find.byKey(const Key('next-due')), findsOneWidget);
    });
  });

  group('repaying', () {
    final uuid = RegExp(r'^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$');

    Future<void> startRepay(WidgetTester tester, FakeBankApi api) async {
      await openLoans(tester, api);
      await tap(tester, 'loan-ln1');
      await tap(tester, 'repay');
    }

    testWidgets('the overdue amount in one tap, a confirmation, then paid', (tester) async {
      final api = aminaBank()..loanList.add(aminaLoan());
      await startRepay(tester, api);
      await tap(tester, 'fill-overdue');
      await tap(tester, 'continue');
      expect(textOf(tester, 'repay-total'), 'TSh 93,513.59');
      expect(api.repayments, isEmpty, reason: 'nothing goes before the customer confirms');

      await tap(tester, 'confirm-repay');
      final r = api.repayments.single;
      expect(r.loan, 'ln1');
      expect(r.amount, 9351359);
      expect(r.key, matches(uuid));
      expect(find.text('Payment made'), findsOneWidget);
      expect(find.byKey(const Key('prepaid-note')), findsNothing);
    });

    testWidgets('paying more than is due says it lowers the instalments to come', (tester) async {
      final api = aminaBank()..loanList.add(aminaLoan(current: true));
      await startRepay(tester, api);
      await tester.enterText(find.byKey(const Key('repay-amount')), '200,000');
      await tap(tester, 'continue');
      await tap(tester, 'confirm-repay');
      expect(textOf(tester, 'prepaid-note'), contains('TSh 108,320.01'));
    });

    testWidgets('an unknown outcome is retried with the same key; a refusal makes the next try a new one', (
      tester,
    ) async {
      final api = aminaBank()..loanList.add(aminaLoan());
      api.repayOutcomes.addAll([
        const ApiException(code: ApiException.network, message: 'timeout'),
        const ApiException(code: 'loan_busy', message: 'server words', status: 422),
        const ApiException(code: 'insufficient_funds', message: 'server words', status: 422),
        RepaymentStatus.failed, // the ledger refused it after all
        RepaymentStatus.posting,
      ]);
      await startRepay(tester, api);
      await tap(tester, 'fill-overdue');
      await tap(tester, 'continue');

      await tap(tester, 'confirm-repay');
      expect(find.byKey(const Key('repay-error')), findsOneWidget);
      await tap(tester, 'confirm-repay');
      expect(find.text('A payment on this loan is still going through. Try again in a moment.'), findsOneWidget);
      await tap(tester, 'confirm-repay');
      expect(find.text("There isn't enough money in your repayment account for this payment."), findsOneWidget);
      await tap(tester, 'confirm-repay');
      expect(find.text("There isn't enough money in your repayment account for this payment."), findsOneWidget);
      await tap(tester, 'confirm-repay');
      expect(find.text('On its way'), findsOneWidget);

      final keys = api.repayments.map((r) => r.key).toList();
      expect(keys[0], keys[1], reason: 'no answer: the same payment');
      expect(keys[1], keys[2], reason: 'still busy: nothing was taken');
      expect(keys[3], isNot(keys[2]), reason: 'refused: a new payment');
      expect(keys[4], isNot(keys[3]), reason: 'refused by the ledger: a new payment');
      expect(find.textContaining('server words'), findsNothing);
    });

    testWidgets('changing the details makes a new key', (tester) async {
      final api = aminaBank()..loanList.add(aminaLoan());
      api.repayOutcomes.add(const ApiException(code: ApiException.network, message: 'timeout'));
      await startRepay(tester, api);
      await tap(tester, 'fill-overdue');
      await tap(tester, 'continue');
      await tap(tester, 'confirm-repay');
      await tap(tester, 'change-details');
      await tester.enterText(find.byKey(const Key('repay-amount')), '50,000');
      await tap(tester, 'continue');
      await tap(tester, 'confirm-repay');
      expect(api.repayments[1].key, isNot(api.repayments[0].key));
      expect(api.repayments[1].amount, 5000000);
    });

    testWidgets('more than is owed is refused in words that point to paying off', (tester) async {
      final api = aminaBank()..loanList.add(aminaLoan());
      api.repayOutcomes.add(const ApiException(code: 'more_than_owed', message: 'server words', status: 422));
      await startRepay(tester, api);
      await tester.enterText(find.byKey(const Key('repay-amount')), '5,000,000');
      await tap(tester, 'continue');
      await tap(tester, 'confirm-repay');
      expect(find.text('This is more than you owe. To clear the loan, use Pay off.'), findsOneWidget);
    });
  });

  group('paying off', () {
    final payoff = LoanPayoff(
      overdue: 9351359,
      principalOutstanding: 92332001,
      accruedInterest: 553992,
      amount: 102237352,
      asOf: DateTime(2026, 12, 4),
    );

    testWidgets('the payoff quote first, then exactly that amount', (tester) async {
      final api = aminaBank()
        ..loanList.add(aminaLoan())
        ..payoffToReturn = payoff;
      await openLoans(tester, api);
      await tap(tester, 'loan-ln1');
      await tap(tester, 'payoff');
      expect(api.calls, contains('payoff:ln1'));
      expect(textOf(tester, 'payoff-overdue'), 'TSh 93,513.59');
      expect(textOf(tester, 'payoff-principal'), 'TSh 923,320.01');
      expect(textOf(tester, 'payoff-interest'), 'TSh 5,539.92');
      expect(textOf(tester, 'repay-total'), 'TSh 1,022,373.52');
      expect(api.repayments, isEmpty);

      await tap(tester, 'confirm-repay');
      expect(api.repayments.single.amount, 102237352);
      expect(find.text('Loan paid off'), findsOneWidget);
    });

    testWidgets('a payoff that changed meanwhile is quoted again, under a new key', (tester) async {
      final api = aminaBank()
        ..loanList.add(aminaLoan())
        ..payoffToReturn = payoff
        ..repayOutcomes.add(const ApiException(code: 'payoff_amount', message: 'server words', status: 422));
      await openLoans(tester, api);
      await tap(tester, 'loan-ln1');
      await tap(tester, 'payoff');
      api.payoffToReturn = LoanPayoff(
        overdue: 9351359,
        principalOutstanding: 92332001,
        accruedInterest: 584773,
        amount: 102268133,
        asOf: DateTime(2026, 12, 4),
      );
      await tap(tester, 'confirm-repay');
      expect(find.text('The amount that clears the loan has changed. Check the new amount, then pay.'), findsOneWidget);
      expect(textOf(tester, 'repay-total'), 'TSh 1,022,681.33');

      await tap(tester, 'confirm-repay');
      expect(api.repayments[1].amount, 102268133);
      expect(api.repayments[1].key, isNot(api.repayments[0].key));
    });
  });

  testWidgets('in Swahili', (tester) async {
    final api = aminaBank()..loanList.add(aminaLoan());
    await openLoans(tester, api, store: MemoryStore({LocaleController.key: 'sw'}));
    expect(find.text('Mikopo'), findsWidgets);
    expect(find.text('Umechelewa siku 12: TSh 93,513.59 zimepita muda.'), findsOneWidget);
    await tap(tester, 'loan-ln1');
    expect(find.text('Lipa sasa'), findsOneWidget);
    expect(find.text('Maliza mkopo'), findsOneWidget);
  });
}
