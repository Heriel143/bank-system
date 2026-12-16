import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';

import 'support/fake_adapter.dart';

Map<String, dynamic> deviceLogin(String access, String refresh, String device, String secret) => {
  ...tokens(access, refresh),
  'device_id': device,
  'device_secret': secret,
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

  test('signing up keeps the tokens and the phone\'s credentials', () async {
    final adapter = FakeAdapter((r) async => (status: 201, body: deviceLogin('a1', 'r1', 'd1', 's1')));
    await api(adapter).signUp('baraka@example.com', '4826');
    final req = adapter.requests.single;
    expect(req.path, '/v1/auth/signup');
    expect(req.json['email'], 'baraka@example.com');
    expect(req.json['pin'], '4826');
    expect(req.json['device_name'], startsWith('BOT on'));
    expect(req.auth, isNull);
    expect(tokenStore.accessToken, 'a1');
    expect(store.values[TokenStore.refreshKey], 'r1');
    expect((await tokenStore.readDevice())?.id, 'd1');
    expect(await tokenStore.readDeviceSecret(), 's1');
  });

  test('the phone check: start, verify, complete', () async {
    final adapter = FakeAdapter(
      (r) async => switch (r.path) {
        '/v1/auth/phone/start' => (
          status: 201,
          body: {
            'challenge_id': 'c1',
            'masked_phone': '+255 754 ••• 102',
            'expires_at': '2026-12-16T10:05:00Z',
            'resend_at': '2026-12-16T10:01:00Z',
          },
        ),
        '/v1/auth/phone/verify' => ok({'phone_token': 't1'}),
        _ => ok(deviceLogin('a2', 'r2', 'd2', 's2')),
      },
    );
    final client = api(adapter);
    final ch = await client.startPhone(
      purpose: PhonePurpose.resetPin,
      name: 'Baraka Kweka',
      accountNumber: '0010000000025',
      phone: '0754 000 102',
    );
    expect(ch.id, 'c1');
    expect(ch.maskedPhone, '+255 754 ••• 102');
    expect(ch.resendAt, DateTime.utc(2026, 12, 16, 10, 1));
    expect(adapter.requests.last.json['purpose'], 'reset_pin');
    expect(await client.verifyPhone('c1', '123456'), 't1');
    await client.completePhone('t1', newPin: '5071');
    final body = adapter.requests.last.json;
    expect(body['new_pin'], '5071');
    expect(body.containsKey('pin'), isFalse);
    expect((await tokenStore.readDevice())?.id, 'd2');
  });

  test('a wrong code carries its tries left', () async {
    final adapter = FakeAdapter(
      (r) async => (
        status: 422,
        body: {
          'error': {
            'code': 'wrong_code',
            'message': 'wrong code',
            'details': {'tries_left': 3},
          },
        },
      ),
    );
    await expectLater(
      api(adapter).verifyPhone('c1', '000000'),
      throwsA(isA<ApiException>().having((e) => e.details['tries_left'], 'tries left', 3)),
    );
  });

  test('a PIN login sends the phone\'s credentials', () async {
    await tokenStore.saveDevice('d1', 's1');
    final adapter = FakeAdapter((r) async => ok(deviceLogin('a3', 'r3', 'd1', 's1')));
    await api(adapter).pinLogin('4826');
    expect(adapter.requests.single.json, {'device_id': 'd1', 'device_secret': 's1', 'pin': '4826'});
    expect(tokenStore.accessToken, 'a3');
  });

  test('a phone BOT no longer trusts is forgotten here too', () async {
    await tokenStore.saveDevice('d1', 's1');
    await tokenStore.saveName('Baraka', 'Kweka');
    final adapter = FakeAdapter((r) async => error(422, 'device_not_trusted'));
    await expectLater(api(adapter).pinLogin('4826'), throwsA(isA<ApiException>()));
    expect(await tokenStore.readDevice(), isNull);
    expect(store.values, isEmpty);
  });

  test('a wrong PIN keeps the phone', () async {
    await tokenStore.saveDevice('d1', 's1');
    final adapter = FakeAdapter((r) async => error(422, 'wrong_pin'));
    await expectLater(api(adapter).pinLogin('9999'), throwsA(isA<ApiException>()));
    expect(await tokenStore.readDevice(), isNotNull);
  });

  test('no phone, no request', () async {
    final adapter = FakeAdapter((r) async => ok({}));
    await expectLater(
      api(adapter).pinLogin('4826'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'device_not_trusted')),
    );
    expect(adapter.requests, isEmpty);
  });

  test('signing out keeps the phone; forgetting it signs it out on the server', () async {
    final adapter = FakeAdapter(
      (r) async => r.path == '/v1/auth/pin-login' ? ok(deviceLogin('a4', 'r4', 'd1', 's1')) : ok(null),
    );
    await tokenStore.saveDevice('d1', 's1');
    final client = api(adapter);
    await client.pinLogin('4826');
    await client.logout();
    expect(await tokenStore.readDevice(), isNotNull);

    await client.pinLogin('4826');
    await client.forgetDevice();
    expect(adapter.requests.last.method, 'DELETE');
    expect(adapter.requests.last.path, '/v1/auth/devices/d1');
    expect(adapter.requests.last.auth, 'Bearer a4');
    expect(await tokenStore.readDevice(), isNull);
  });
}
