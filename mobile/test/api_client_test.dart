import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';

import 'support/fake_adapter.dart';

const customerJson = {
  'id': 'c1',
  'customer_number': 'KB00000042',
  'user_id': 'u1',
  'first_name': 'Amina',
  'middle_name': '',
  'last_name': 'Juma',
  'date_of_birth': '1994-07-21',
  'gender': 'female',
  'phone': '+255754123456',
  'nationality': 'TZ',
  'nida_number': '19940721123450000127',
  'region': 'Arusha',
  'district': 'Arusha City',
  'street': 'Sokoine Road',
  'occupation': 'Teacher',
  'home_branch_id': 'b2',
  'status': 'pending_kyc',
  'created_at': '2026-12-01T10:00:00Z',
  'updated_at': '2026-12-01T10:00:00Z',
};

const productJson = {
  'id': 'p1',
  'code': 'SAV-TZS',
  'name': 'Akiba Savings',
  'type': 'savings',
  'currency': 'TZS',
  'min_balance': 1000000,
  'daily_withdrawal_limit': 200000000,
  'interest_rate_bps': 350,
};

void main() {
  late MemoryStore store;
  late TokenStore tokenStore;

  setUp(() {
    store = MemoryStore();
    tokenStore = TokenStore(store);
  });

  HttpBankApi api(FakeAdapter adapter) =>
      HttpBankApi(baseUrl: 'http://bank.test', tokens: tokenStore, adapter: adapter);

  test('login saves the tokens: the refresh token in the store', () async {
    final adapter = FakeAdapter((r) async => ok(tokens('a1', 'r1')));
    await api(adapter).login('amina@example.com', 'correct horse battery staple');

    final req = adapter.requests.single;
    expect(req.method, 'POST');
    expect(req.path, '/v1/auth/login');
    expect(req.json, {'email': 'amina@example.com', 'password': 'correct horse battery staple'});
    expect(req.auth, isNull, reason: 'signing in needs no token');
    expect(tokenStore.accessToken, 'a1');
    expect(store.values[TokenStore.refreshKey], 'r1');
  });

  test('requests carry the access token', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter(
      (r) async => ok({
        'branches': [
          {'id': 'b1', 'code': 'HQ', 'name': 'Dar es Salaam HQ', 'region': 'Dar es Salaam', 'district': 'Ilala'},
        ],
      }),
    );
    final branches = await api(adapter).branches();
    expect(branches.single.name, 'Dar es Salaam HQ');
    expect(adapter.requests.single.auth, 'Bearer a1');
  });

  test('errors become ApiExceptions, with their field messages', () async {
    final adapter = FakeAdapter(
      (r) async => error(422, 'invalid_input', 'invalid input', {'phone': 'must be a Tanzanian mobile number'}),
    );
    await expectLater(
      api(adapter).register('amina@example.com', 'short'),
      throwsA(
        isA<ApiException>()
            .having((e) => e.status, 'status', 422)
            .having((e) => e.code, 'code', 'invalid_input')
            .having((e) => e.fields['phone'], 'phone', 'must be a Tanzanian mobile number'),
      ),
    );
  });

  test('a server that cannot be reached is a network error', () async {
    final adapter = FakeAdapter((r) async => throw Exception('connection refused'));
    await expectLater(
      api(adapter).register('a@b.co', 'correct horse battery'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'network')),
    );
  });

  test('field errors carry their stable reasons', () async {
    final adapter = FakeAdapter(
      (r) async => (
        status: 422,
        body: {
          'error': {
            'code': 'invalid_input',
            'message': 'invalid input: phone',
            'fields': {'phone': 'another customer has this phone number'},
            'field_codes': {'phone': 'phone_taken'},
          },
        },
      ),
    );
    await expectLater(
      api(adapter).createProfile(
        const CustomerDetails(
          firstName: 'A',
          lastName: 'B',
          dateOfBirth: '1990-01-01',
          gender: 'female',
          phone: '+255754123456',
          region: 'R',
          district: 'D',
          street: 'S',
          homeBranchId: 'b1',
        ),
      ),
      throwsA(isA<ApiException>().having((e) => e.fieldCodes, 'fieldCodes', {'phone': 'phone_taken'})),
    );
  });

  test("my profile has the bank's latest decision, once there is one", () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter(
      (r) async => ok({
        ...customerJson,
        'latest_review': {
          'decision': 'more_info',
          'reason': 'The ID photo is blurred.',
          'decided_at': '2026-12-03T10:00:00Z',
        },
      }),
    );
    final c = (await api(adapter).me())!;
    expect(c.latestReview!.reason, 'The ID photo is blurred.');
    expect(c.askedForMore, isTrue);

    final none = FakeAdapter((r) async => ok(customerJson));
    expect((await api(none).me())!.latestReview, isNull);
  });

  test('me is null before the customer makes a profile', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter((r) async => error(404, 'not_found', 'create your customer profile first'));
    expect(await api(adapter).me(), isNull);
  });

  test('profile details are sent in exactly the server shape, and read back', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter((r) async => (status: 201, body: customerJson));
    final c = await api(adapter).createProfile(
      const CustomerDetails(
        firstName: 'Amina',
        lastName: 'Juma',
        dateOfBirth: '1994-07-21',
        gender: 'female',
        phone: '+255754123456',
        nidaNumber: '19940721123450000127',
        region: 'Arusha',
        district: 'Arusha City',
        street: 'Sokoine Road',
        homeBranchId: 'b2',
      ),
    );
    final body = adapter.requests.single.json;
    expect(body.keys.toSet(), {
      'first_name', 'middle_name', 'last_name', 'date_of_birth', 'gender', 'phone', 'nationality', //
      'nida_number', 'region', 'district', 'street', 'occupation', 'home_branch_id',
    });
    expect(body['nationality'], 'TZ');
    expect(c.status, CustomerStatus.pendingKyc);
    expect(c.customerNumber, 'KB00000042');
    expect(c.details.homeBranchId, 'b2');
  });

  test('documents are uploaded as multipart, with their type and media type', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter(
      (r) async => (
        status: 201,
        body: {
          'id': 'd1',
          'doc_type': 'selfie',
          'content_type': 'image/jpeg',
          'size_bytes': 4,
          'sha256': 'ab',
          'uploaded_at': '2026-12-01T10:00:00Z',
        },
      ),
    );
    final doc = await api(
      adapter,
    ).uploadDocument(DocumentType.selfie, const DocumentFile(bytes: [0xFF, 0xD8, 0xFF, 0xE0], filename: 'me.png'));
    final req = adapter.requests.single;
    expect(req.path, '/v1/customers/me/documents');
    expect(req.headers['content-type'] ?? req.headers['Content-Type'], startsWith('multipart/form-data'));
    expect(req.text, contains('name="type"'));
    expect(req.text, contains('selfie'));
    expect(req.text, contains('filename="me.png"'));
    // The bytes are a JPEG, whatever the name says.
    expect(req.text, contains('content-type: image/jpeg'));
    expect(doc.type, DocumentType.selfie);
  });

  test('accounts, with balances in minor units', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter(
      (r) async => ok({
        'accounts': [
          {
            'id': 'acc1',
            'account_number': '0110000012',
            'customer_id': 'c1',
            'product': productJson,
            'branch_id': 'b1',
            'currency': 'TZS',
            'status': 'active',
            'balance': 125000000,
            'opened_channel': 'app',
            'opened_at': '2026-12-01T10:00:00Z',
          },
        ],
      }),
    );
    final list = await api(adapter).accounts();
    expect(list.single.balance, 125000000);
    expect(list.single.product.interestRateBps, 350);
  });

  test('history pages by cursor, and the last page has none', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter((r) async {
      final first = r.query['cursor'] == null;
      return ok({
        'entries': [
          {
            'id': first ? 2 : 1,
            'description': 'Cash deposit',
            'direction': 'credit',
            'amount': 5000000,
            'currency': 'TZS',
            'at': '2026-12-01T10:00:00Z',
          },
        ],
        if (first) 'next_cursor': 'abc',
      });
    });
    final client = api(adapter);
    final page1 = await client.history('acc1', limit: 1);
    expect(page1.nextCursor, 'abc');
    expect(page1.entries.single.isCredit, isTrue);
    final page2 = await client.history('acc1', cursor: page1.nextCursor, limit: 1);
    expect(page2.nextCursor, isNull);
    expect(adapter.requests[0].path, '/v1/accounts/acc1/transactions');
    expect(adapter.requests[0].query, {'limit': '1'});
    expect(adapter.requests[1].query, {'limit': '1', 'cursor': 'abc'});
  });

  test('logout forgets the tokens, even when the server cannot be reached', () async {
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    final adapter = FakeAdapter((r) async => throw Exception('offline'));
    await api(adapter).logout();
    expect(adapter.requests.single.json, {'refresh_token': 'r1'});
    expect(tokenStore.accessToken, isNull);
    expect(store.values, isEmpty);
  });
}
