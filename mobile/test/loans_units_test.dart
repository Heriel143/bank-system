import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/l10n/gen/app_localizations.dart';
import 'package:kilele_bank/screens/loan_detail_screens.dart';
import 'package:kilele_bank/screens/loan_screens.dart';
import 'package:kilele_bank/widgets/common.dart';

import 'money_units_test.dart' show field, rule;
import 'support/fake_adapter.dart';

// Shapes as the server sends them (from a live quote on the demo stack).
const productJson = {
  'id': 'ee8dd056-a980-420a-a673-b669de42bad1',
  'code': 'LN-SALARY',
  'name': 'Salary Loan',
  'currency': 'TZS',
  'annual_rate_bps': 1800,
  'min_amount': 10000000,
  'max_amount': 1000000000,
  'min_term_months': 3,
  'max_term_months': 24,
  'processing_fee_bps': 100,
  'penalty_bps': 200,
  'grace_days': 3,
  'approval_limit': 500000000,
};

const quoteJson = {
  'product': productJson,
  'amount': 100000000,
  'term_months': 3,
  'instalment': 34338296,
  'total_interest': 3014889,
  'total_repaid': 103014889,
  'fee': 1000000,
  'net_disbursed': 99000000,
  'schedule': [
    {
      'number': 1,
      'due_date': '2027-01-04T00:00:00Z',
      'principal': 32838296,
      'interest': 1500000,
      'payment': 34338296,
      'balance': 67161704,
    },
    {
      'number': 2,
      'due_date': '2027-02-04T00:00:00+03:00',
      'principal': 33330870,
      'interest': 1007426,
      'payment': 34338296,
      'balance': 33830834,
    },
  ],
};

const applicationJson = {
  'id': 'la1',
  'number': 'LA0000001',
  'customer_id': 'c1',
  'product': productJson,
  'branch_id': 'b1',
  'amount': 100000000,
  'term_months': 12,
  'purpose': 'School fees',
  'monthly_income': 80000000,
  'repayment_account_id': 'acc1',
  'channel': 'app',
  'instalment': 9167999,
  'existing_instalments': 0,
  'affordable': true,
  'status': 'declined',
  'recommended_by': 'u9',
  'recommend_reason': 'Payslips missing',
  'created_at': '2026-12-04T06:53:24Z',
};

const instalmentJson = {
  'number': 1,
  'due_date': '2027-01-04',
  'principal': 7667999,
  'interest': 1500000,
  'penalty': 0,
  'payment': 9167999,
  'paid_principal': 1000000,
  'paid_interest': 1500000,
  'paid_penalty': 0,
  'owed': 6667999,
  'status': 'overdue',
};

const loanJson = {
  'id': 'ln1',
  'number': 'LN0000001',
  'application_id': 'la1',
  'customer_id': 'c1',
  'branch_id': 'b1',
  'product': productJson,
  'principal': 100000000,
  'fee': 1000000,
  'annual_rate_bps': 1800,
  'term_months': 12,
  'instalment': 9167999,
  'repayment_account_id': 'acc1',
  'status': 'active',
  'days_in_arrears': 5,
  'classification': 'current',
  'outstanding': 99167999,
  'principal_outstanding': 99000000,
  'overdue': 6667999,
  'next_due': instalmentJson,
  'schedule': [instalmentJson],
  'postings': [
    {
      'id': 'p1',
      'kind': 'disbursement',
      'amount': 100000000,
      'source': 'system',
      'status': 'posted',
      'created_at': '2026-12-04T07:00:00Z',
    },
    {
      'id': 'p2',
      'kind': 'repayment',
      'amount': 2500000,
      'source': 'app',
      'instalment': 1,
      'status': 'posted',
      'created_at': '2026-12-05T07:00:00Z',
    },
    {
      'id': 'p3',
      'kind': 'repayment',
      'amount': 9000000,
      'source': 'auto',
      'status': 'failed',
      'failure_reason': 'insufficient_funds',
      'created_at': '2027-01-04T07:00:00Z',
    },
  ],
  'disbursed_at': '2026-12-04T07:00:00Z',
};

void main() {
  final en = lookupAppLocalizations(const Locale('en'));
  final sw = lookupAppLocalizations(const Locale('sw'));

  group('models', () {
    test('a quote, with its schedule on calendar days whatever the time zone', () {
      final q = LoanQuote.fromJson(quoteJson);
      expect(q.instalment, 34338296);
      expect(q.netDisbursed, 99000000);
      expect(q.product.allowsAmount(10000000), isTrue);
      expect(q.product.allowsAmount(9999999), isFalse);
      expect(q.product.allowsTerm(25), isFalse);
      expect(q.schedule.map((s) => s.dueDate), [DateTime(2027, 1, 4), DateTime(2027, 2, 4)]);
      expect(q.schedule.first.balance, 67161704);
    });

    test("an application, and why it was refused: the officer's reason for a decline", () {
      final a = LoanApplication.fromJson(applicationJson);
      expect(a.status, LoanApplicationStatus.declined);
      expect(a.refusalReason, 'Payslips missing');
      expect(a.status.canCancel, isFalse);
      expect(LoanApplicationStatus.submitted.canCancel, isTrue);
      expect(LoanApplicationStatus.recommended.canCancel, isTrue);
      expect(LoanApplicationStatus.approved.canCancel, isFalse);

      final rejected = LoanApplication.fromJson({
        ...applicationJson,
        'status': 'rejected',
        'decision_reason': 'Over limit',
      });
      expect(rejected.refusalReason, 'Over limit');
      final disbursed = LoanApplication.fromJson({...applicationJson, 'status': 'disbursed', 'loan_id': 'ln1'});
      expect(disbursed.refusalReason, '');
      expect(disbursed.loanId, 'ln1');
    });

    test('a loan: arrears, next due, schedule, and repayments newest first', () {
      final l = Loan.fromJson(loanJson);
      expect(l.inArrears, isTrue);
      expect(l.nextDue!.owed, 6667999);
      expect(l.nextDue!.paid, 2500000);
      expect(l.nextDue!.dueDate, DateTime(2027, 1, 4));
      expect(l.schedule.single.status, InstalmentStatus.overdue);
      expect(l.repayments.map((p) => p.id), ['p3', 'p2']);
      expect(l.repayments.first.failureReason, 'insufficient_funds');
      expect(l.repayments.last.instalment, 1);
    });

    test('a loan in brief has no schedule, and a paid-off one no next due', () {
      final brief = {...loanJson}
        ..remove('schedule')
        ..remove('postings')
        ..remove('next_due');
      final l = Loan.fromJson({...brief, 'status': 'closed', 'overdue': 0, 'days_in_arrears': 0});
      expect(l.schedule, isEmpty);
      expect(l.nextDue, isNull);
      expect(l.status, LoanStatus.closed);
      expect(l.inArrears, isFalse);
    });

    test("my loans leave out a loan whose disbursement failed: it doesn't exist for the customer", () {
      final m = MyLoans.fromJson({
        'applications': [applicationJson],
        'loans': [
          loanJson,
          {...loanJson, 'id': 'ln2', 'status': 'failed'},
        ],
      });
      expect(m.applications.single.id, 'la1');
      expect(m.loans.map((l) => l.id), ['ln1']);
    });

    test('a payoff, and a repayment with what it prepaid', () {
      final p = LoanPayoff.fromJson({
        'loan_id': 'ln1',
        'as_of': '2026-12-20',
        'overdue': 0,
        'principal_outstanding': 99000000,
        'accrued_interest': 791507,
        'amount': 99791507,
      });
      expect(p.amount, 99791507);
      expect(p.asOf, DateTime(2026, 12, 20));

      final r = Repayment.fromJson({
        'id': 'rp1',
        'kind': 'repayment',
        'amount': 10000000,
        'source': 'app',
        'status': 'posted',
        'created_at': '2026-12-04T07:00:00Z',
        'allocation': {
          'lines': [
            {'number': 1, 'interest': 1500000, 'principal': 7667999},
          ],
          'prepay': 832001,
        },
      });
      expect(r.status, RepaymentStatus.posted);
      expect(r.prepaid, 832001);
      expect(Repayment.fromJson({'id': 'x', 'amount': 1, 'status': 'posting', 'allocation': null}).prepaid, 0);
    });
  });

  group('HTTP client', () {
    late TokenStore tokens;

    setUp(() async {
      tokens = TokenStore(MemoryStore());
      await tokens.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    });

    HttpBankApi api(FakeAdapter adapter) => HttpBankApi(baseUrl: 'http://bank.test', tokens: tokens, adapter: adapter);

    test('products and a quote', () async {
      final adapter = FakeAdapter(
        (r) async => r.path == '/v1/loan-products'
            ? ok({
                'products': [productJson],
              })
            : ok(quoteJson),
      );
      final client = api(adapter);
      expect((await client.loanProducts()).single.code, 'LN-SALARY');
      final q = await client.loanQuote('lp1', 100000000, 3);
      expect(q.termMonths, 3);
      final seen = adapter.requests.last;
      expect(seen.path, '/v1/loans/quote');
      expect(seen.query, {'product': 'lp1', 'amount': '100000000', 'term': '3'});
      expect(seen.auth, 'Bearer a1');
    });

    test('applying sends the server shape; cancelling posts to the application', () async {
      final adapter = FakeAdapter((r) async => (status: r.path.endsWith('/cancel') ? 200 : 201, body: applicationJson));
      final client = api(adapter);
      await client.applyForLoan(
        const LoanApplicationRequest(
          productId: 'lp1',
          amount: 100000000,
          termMonths: 12,
          purpose: 'School fees',
          monthlyIncome: 80000000,
          repaymentAccountId: 'acc1',
        ),
      );
      final apply = adapter.requests.first;
      expect(apply.method, 'POST');
      expect(apply.path, '/v1/loans/applications');
      expect(apply.json, {
        'product_id': 'lp1',
        'amount': 100000000,
        'term_months': 12,
        'purpose': 'School fees',
        'monthly_income': 80000000,
        'repayment_account_id': 'acc1',
      });
      await client.cancelLoanApplication('la1');
      expect(adapter.requests.last.method, 'POST');
      expect(adapter.requests.last.path, '/v1/loans/applications/la1/cancel');
    });

    test('my loans, a loan and its payoff', () async {
      final adapter = FakeAdapter(
        (r) async => switch (r.path) {
          '/v1/loans' => ok({
            'applications': [applicationJson],
            'loans': [loanJson],
          }),
          '/v1/loans/ln1/payoff' => ok({
            'loan_id': 'ln1',
            'as_of': '2026-12-20',
            'overdue': 0,
            'principal_outstanding': 1,
            'accrued_interest': 2,
            'amount': 3,
          }),
          _ => ok(loanJson),
        },
      );
      final client = api(adapter);
      expect((await client.myLoans()).loans.single.number, 'LN0000001');
      expect((await client.loan('ln1')).schedule, hasLength(1));
      expect((await client.loanPayoff('ln1')).amount, 3);
      expect(adapter.requests.map((r) => r.path), ['/v1/loans', '/v1/loans/ln1', '/v1/loans/ln1/payoff']);
    });

    test('a repayment carries its idempotency key, the same on a retry; 202 is still posting', () async {
      final adapter = FakeAdapter(
        (r) async => (status: 202, body: {'id': 'rp1', 'amount': 10000000, 'status': 'posting'}),
      );
      final client = api(adapter);
      final r = await client.repayLoan('ln1', 10000000, idempotencyKey: 'k-1', confirmToken: 'c-1');
      await client.repayLoan('ln1', 10000000, idempotencyKey: 'k-1', confirmToken: 'c-1');
      final seen = adapter.requests.first;
      expect(seen.method, 'POST');
      expect(seen.path, '/v1/loans/ln1/repayments');
      expect(seen.headers['Idempotency-Key'], 'k-1');
      expect(seen.json, {'amount': 10000000});
      expect(adapter.requests.last.headers['Idempotency-Key'], 'k-1');
      expect(seen.headers['X-Confirm-Token'], 'c-1');
      expect(r.status, RepaymentStatus.posting);
    });

    test('a refusal comes back with its code', () async {
      final adapter = FakeAdapter((r) async => error(422, 'more_than_owed', 'this is more than the payoff'));
      final err = await api(adapter)
          .repayLoan('ln1', 1, idempotencyKey: 'k', confirmToken: 'c')
          .then<ApiException?>((_) => null, onError: (Object e) => e as ApiException);
      expect(err!.code, 'more_than_owed');
      expect(repaymentOutcomeUnknown(err), isFalse);
    });
  });

  group('error codes in words', () {
    final rules = {
      'repayment_account_currency': en.errRepaymentAccountCurrency,
      'account_not_active': en.errAccountNotActive,
      'customer_not_active': en.errLoanCustomerNotActive,
      'invalid_application_status': en.errApplicationStatus,
      'loan_not_active': en.errLoanNotActive,
      'loan_busy': en.errLoanBusy,
      'nothing_owed': en.errNothingOwed,
      'more_than_owed': en.errMoreThanOwed,
      'payoff_amount': en.errPayoffAmount,
      'insufficient_funds': en.errRepayInsufficientFunds,
      'min_balance': en.errRepayMinBalance,
      'idempotency_key_reused': en.errRepaymentKeyReused,
    };
    for (final MapEntry(key: code, value: words) in rules.entries) {
      test(code, () {
        expect(loanErrorText(en, rule(code)), words);
        expect(loanErrorText(sw, rule(code)), isNot(words), reason: 'Swahili has its own');
        expect(loanErrorText(sw, rule(code)), isNot(contains('server words')));
      });
    }

    test('a conflict on the key is a rule like any other, in both languages', () {
      const e = ApiException(code: 'idempotency_key_reused', message: 'server words', status: 409);
      expect(errorText(en, e), en.errRepaymentKeyReused);
      expect(errorText(sw, e), sw.errRepaymentKeyReused);
    });

    final p = LoanProduct.fromJson(productJson);
    test('amount and term out of range: with the limits', () {
      expect(loanFieldText(en, p, 'amount', 'out_of_range', 'x'), 'Between TSh 100,000.00 and TSh 10,000,000.00');
      expect(loanFieldText(en, p, 'term_months', 'out_of_range', 'x'), 'Between 3 and 24 months');
      expect(loanFieldText(sw, p, 'term_months', 'out_of_range', 'x'), 'Kati ya miezi 3 na 24');
      expect(loanFieldText(en, p, 'term', 'out_of_range', 'x'), 'Between 3 and 24 months');
    });

    test('and without a product: still words, not the server message', () {
      expect(serverFieldErrors(en, field('amount', 'out_of_range')), {'amount': en.issueOutOfRange});
      expect(serverFieldErrors(en, field('purpose', 'required')), {'purpose': en.issueRequired});
      expect(serverFieldErrors(en, field('monthly_income', 'invalid')), {'monthly_income': en.issueAmount});
      expect(serverFieldErrors(en, field('amount', 'invalid')), {'amount': en.issueAmount});
      expect(serverFieldErrors(en, field('repayment_account_id', 'not_found')), {
        'repayment_account_id': en.issueLoanAccount,
      });
      expect(serverFieldErrors(sw, field('amount', 'out_of_range'))['amount'], sw.issueOutOfRange);
    });
  });

  test('which failures leave a repayment unknown, so a retry keeps its key', () {
    expect(repaymentOutcomeUnknown(const ApiException(code: ApiException.network, message: 'x')), isTrue);
    expect(repaymentOutcomeUnknown(const ApiException(code: 'internal', message: 'x', status: 500)), isTrue);
    expect(repaymentOutcomeUnknown(const ApiException(code: 'unavailable', message: 'x', status: 503)), isTrue);
    expect(repaymentOutcomeUnknown(rule('loan_busy')), isTrue);
    expect(repaymentOutcomeUnknown(rule('insufficient_funds')), isFalse);
    expect(repaymentOutcomeUnknown(rule('payoff_amount')), isFalse);
    expect(repaymentOutcomeUnknown(StateError('x')), isTrue);
  });

  test('every loan string is in Swahili too', () {
    for (final (e, s) in [
      (en.loansTitle, sw.loansTitle),
      (en.repayNow, sw.repayNow),
      (en.payOff, sw.payOff),
      (en.monthsCount(1), sw.monthsCount(1)),
      (en.monthsCount(12), sw.monthsCount(12)),
      (en.arrearsWarning(1, 'TSh 1.00'), sw.arrearsWarning(1, 'TSh 1.00')),
      (en.appBodyRecommended, sw.appBodyRecommended),
    ]) {
      expect(s, isNot(e));
    }
    expect(en.monthsCount(1), '1 month');
    expect(sw.monthsCount(12), 'Miezi 12');
  });
}
