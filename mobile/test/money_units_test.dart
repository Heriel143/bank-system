import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/l10n/gen/app_localizations.dart';
import 'package:kilele_bank/screens/statement_screen.dart';
import 'package:kilele_bank/screens/transfer_screens.dart';
import 'package:kilele_bank/util/fees.dart';
import 'package:kilele_bank/util/idempotency.dart';
import 'package:kilele_bank/util/money.dart';
import 'package:kilele_bank/widgets/common.dart';

import 'api_client_test.dart' show productJson;
import 'support/fake_adapter.dart';

ApiException rule(String code) => ApiException(code: code, message: 'server words for $code', status: 422);

ApiException field(String name, String code) => ApiException(
  code: 'invalid_input',
  message: 'invalid input',
  status: 422,
  fields: {name: 'server words for $code'},
  fieldCodes: {name: code},
);

void main() {
  final en = lookupAppLocalizations(const Locale('en'));
  final sw = lookupAppLocalizations(const Locale('sw'));

  group('error codes in words', () {
    final rules = {
      'insufficient_funds': en.errInsufficientFunds,
      'min_balance': en.errMinBalance,
      'transfer_limit': en.errTransferLimit,
      'risk_denied': en.errRiskDenied,
      'account_dormant': en.errAccountDormant,
      'recipient_unavailable': en.errRecipientUnavailable,
      'account_not_active': en.errAccountNotActive,
    };
    for (final MapEntry(key: code, value: words) in rules.entries) {
      test(code, () {
        expect(errorText(en, rule(code)), words);
        expect(errorText(en, rule(code)), isNot(contains('server words')));
        expect(errorText(sw, rule(code)), isNot(words), reason: 'Swahili has its own');
        expect(errorText(sw, rule(code)), isNot(contains('server words')));
      });
    }

    final fields = {
      'recipient_not_found': en.issueRecipientNotFound,
      'same_account': en.issueSameAccount,
      'currency_mismatch': en.issueCurrencyMismatch,
      'invalid_account_number': en.issueAccountNumber,
    };
    for (final MapEntry(key: code, value: words) in fields.entries) {
      test('to_account_number: $code', () {
        final e = field('to_account_number', code);
        expect(serverFieldErrors(en, e), {'to_account_number': words});
        expect(errorText(en, e), words, reason: 'alone, the field reason is the message');
        expect(serverFieldErrors(sw, e)['to_account_number'], isNot(contains('server words')));
        expect(serverFieldErrors(sw, e)['to_account_number'], isNot(words));
      });
    }

    test('amount and month field codes', () {
      expect(serverFieldErrors(en, field('amount', 'invalid_amount')), {'amount': en.issueAmount});
      expect(serverFieldErrors(en, field('month', 'invalid_month')), {'month': en.issueMonth});
    });

    test("a missing idempotency key is the app's fault, not a field to fill in", () {
      final e = field('idempotency_key', 'required');
      expect(errorText(en, e), en.errTransferIncomplete);
      expect(errorText(sw, e), sw.errTransferIncomplete);
    });

    test('a reused key, on sending', () {
      const e = ApiException(code: 'conflict', message: 'conflict: this idempotency key was used', status: 409);
      expect(sendErrorText(en, e), en.errTransferKeyReused);
    });
  });

  group('parseMoney', () {
    test('reads what people type, in minor units', () {
      expect(parseMoney('15,000', 'TZS'), 1500000);
      expect(parseMoney(' 15000.5 ', 'TZS'), 1500050);
      expect(parseMoney('0.25', 'USD'), 25);
      expect(parseMoney('1 250 000.00', 'TZS'), 125000000);
      expect(parseMoney('12.', 'TZS'), 1200);
    });

    test('refuses what isn\'t an amount', () {
      for (final s in ['', 'abc', '1.234', '-5', '1e5', '.5', '1.2.3']) {
        expect(parseMoney(s, 'TZS'), isNull, reason: s);
      }
    });

    test('round-trips with formatMoney', () {
      expect(formatMoney(parseMoney('16,000', 'TZS')!, 'TZS'), 'TSh 16,000.00');
    });
  });

  group('transfer fees', () {
    Account account(Map<String, dynamic> product) => Account.fromJson({
      'id': 'a1',
      'account_number': '0010000000017',
      'product': product,
      'currency': product['currency'],
      'status': 'active',
      'opened_at': '2026-12-01T10:00:00Z',
    });

    test("free to one's own accounts; the tariff otherwise", () {
      final sav = account({...productJson});
      expect(transferFee(sav, own: true), 0);
      expect(transferFee(sav, own: false), 100000);
      expect(transferFee(account({...productJson, 'code': 'CUR-TZS'}), own: false), 50000);
      expect(transferFee(account({...productJson, 'code': 'NEW'}), own: false), isNull, reason: 'unknown: say so');
    });

    test("the product's own fee wins, if the server sends one", () {
      expect(transferFee(account({...productJson, 'transfer_fee': 70000}), own: false), 70000);
    });
  });

  test('idempotency keys are random version-4 UUIDs', () {
    final keys = {for (var i = 0; i < 100; i++) newIdempotencyKey()};
    expect(keys, hasLength(100));
    for (final k in keys) {
      expect(k, matches(RegExp(r'^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$')));
    }
  });

  test('statement months run from the opening month to now, newest first', () {
    expect(statementMonths(DateTime(2026, 10, 20), DateTime(2027, 1, 4)), ['2027-01', '2026-12', '2026-11', '2026-10']);
    expect(statementMonths(DateTime(2026, 12, 3), DateTime(2026, 12, 4)), ['2026-12']);
  });

  group('HTTP client', () {
    late TokenStore tokens;

    setUp(() async {
      tokens = TokenStore(MemoryStore());
      await tokens.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    });

    HttpBankApi api(FakeAdapter adapter) => HttpBankApi(baseUrl: 'http://bank.test', tokens: tokens, adapter: adapter);

    const transferJson = {
      'id': 't1',
      'from_account_id': 'acc1',
      'from_account_number': '0010000000017',
      'to_account_id': 'acc9',
      'to_account_number': '0020000000032',
      'to_name': 'Grace M.',
      'amount': 1500000,
      'fee': 100000,
      'currency': 'TZS',
      'note': 'Lunch',
      'status': 'pending_review',
      'direction': 'sent',
      'risk_reasons': ['new_recipient'],
      'created_at': '2026-12-04T06:53:24Z',
    };

    test('a transfer carries its idempotency key, and the same key on a retry', () async {
      final adapter = FakeAdapter((r) async => (status: 202, body: transferJson));
      final client = api(adapter);
      const req = TransferRequest(toAccountNumber: '0020000000032', amount: 1500000, note: 'Lunch');
      final t = await client.sendTransfer('acc1', req, idempotencyKey: 'k-1', confirmToken: 'c-1');
      await client.sendTransfer('acc1', req, idempotencyKey: 'k-1', confirmToken: 'c-1');

      final seen = adapter.requests.first;
      expect(seen.method, 'POST');
      expect(seen.path, '/v1/accounts/acc1/transfers');
      expect(seen.headers['Idempotency-Key'], 'k-1');
      expect(seen.json, {'to_account_number': '0020000000032', 'amount': 1500000, 'note': 'Lunch'});
      expect(adapter.requests.last.headers['Idempotency-Key'], 'k-1');
      expect(seen.headers['X-Confirm-Token'], 'c-1');
      expect(t.status, TransferStatus.pendingReview);
      expect(t.total, 1600000);
      expect(t.toName, 'Grace M.');
    });

    test('a refusal comes back with its code and field codes', () async {
      final adapter = FakeAdapter(
        (r) async => (
          status: 422,
          body: {
            'error': {
              'code': 'invalid_input',
              'message': 'invalid input',
              'fields': {'to_account_number': 'choose a different account to send to'},
              'field_codes': {'to_account_number': 'same_account'},
            },
          },
        ),
      );
      final err = await api(adapter)
          .sendTransfer(
            'acc1',
            const TransferRequest(toAccountNumber: 'x', amount: 1),
            idempotencyKey: 'k',
            confirmToken: 'c',
          )
          .then<ApiException?>((_) => null, onError: (Object e) => e as ApiException);
      expect(err!.fieldCodes, {'to_account_number': 'same_account'});
    });

    test('lookup, transfers, beneficiaries and charges read their shapes', () async {
      final adapter = FakeAdapter((r) async {
        return switch ((r.method, r.path)) {
          ('GET', '/v1/accounts/lookup') => ok({
            'account_number': r.query['number'],
            'name': 'Grace M.',
            'currency': 'TZS',
            'own': false,
          }),
          ('GET', '/v1/transfers') => ok({
            'transfers': [
              {...transferJson, 'direction': 'received', 'fee': 0, 'status': 'posted'},
            ],
            'next_cursor': 'Mw',
          }),
          ('GET', '/v1/beneficiaries') => ok({
            'beneficiaries': [
              {
                'id': 'b1',
                'nickname': 'Grace',
                'account_number': '0020000000032',
                'name': 'Grace M.',
                'currency': 'TZS',
                'available': false,
                'created_at': '2026-12-04T06:53:24Z',
              },
            ],
          }),
          ('POST', '/v1/beneficiaries') => (status: 201, body: {'id': 'b2', ...r.json, 'name': 'Grace M.'}),
          ('DELETE', '/v1/beneficiaries/b1') => (status: 204, body: null),
          ('GET', '/v1/accounts/acc1/charges') => ok({
            'charges': [
              {
                'id': 'ch1',
                'period': '2026-12',
                'kind': 'interest',
                'gross': 175084,
                'tax': 17508,
                'net': 157576,
                'status': 'posted',
              },
            ],
          }),
          _ => error(404, 'not_found'),
        };
      });
      final c = api(adapter);
      final r = await c.lookup('0020000000032');
      expect((r.name, r.own), ('Grace M.', false));
      expect(adapter.requests.last.query, {'number': '0020000000032'});

      final page = await c.transfers(cursor: 'abc', limit: 5);
      expect(page.transfers.single.isReceived, isTrue);
      expect(page.nextCursor, 'Mw');
      expect(adapter.requests.last.query, {'cursor': 'abc', 'limit': '5'});

      expect((await c.beneficiaries()).single.available, isFalse);
      final b = await c.addBeneficiary('0020000000032', 'Grace');
      expect(b.nickname, 'Grace');
      await c.deleteBeneficiary('b1');
      expect(adapter.requests.last.method, 'DELETE');

      final ch = (await c.charges('acc1')).single;
      expect((ch.isInterest, ch.gross, ch.tax, ch.net), (true, 175084, 17508, 157576));
    });

    test('a statement as JSON, and as PDF bytes', () async {
      final adapter = FakeAdapter((r) async {
        if (r.query['format'] == 'json') {
          return ok({
            'account_number': '0010000000017',
            'currency': 'TZS',
            'month': r.query['month'],
            'opening': 0,
            'money_in': 100,
            'money_out': 40,
            'closing': 60,
            'lines': [
              {'description': 'Fee', 'amount': -40, 'balance': 60, 'at': '2026-12-04T06:53:24Z'},
            ],
          });
        }
        return (status: 200, body: const [0x25, 0x50, 0x44, 0x46, 0x2D]);
      });
      final c = api(adapter);
      final s = await c.statement('acc1', '2026-12');
      expect((s.month, s.closing, s.lines.single.amount), ('2026-12', 60, -40));
      final pdf = await c.statementPdf('acc1', '2026-12');
      expect(pdf.bytes, [0x25, 0x50, 0x44, 0x46, 0x2D]);
      expect(adapter.requests.last.query, {'month': '2026-12', 'format': 'pdf'});
    });

    test("a PDF request's error is read as JSON, not bytes", () async {
      final adapter = FakeAdapter(
        (r) async => error(422, 'invalid_input', 'invalid input', {'month': 'must be a month'}),
      );
      final err = await api(
        adapter,
      ).statementPdf('acc1', '2099-01').then<ApiException?>((_) => null, onError: (Object e) => e as ApiException);
      expect(err!.code, 'invalid_input');
      expect(err.fields, {'month': 'must be a month'});
    });
  });
}
