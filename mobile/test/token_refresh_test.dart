import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';

import 'support/fake_adapter.dart';

/// A server like ours: refresh tokens rotate and work once; access tokens
/// are good until [revoke]d.
class FakeAuthServer {
  String validAccess = 'a1';
  String validRefresh = 'r1';
  int refreshes = 0;
  int _n = 1;

  void revoke() => validAccess = 'expired';

  Future<Reply> handle(Seen r) async {
    if (r.path == '/v1/auth/refresh') {
      if (r.json['refresh_token'] != validRefresh) return error(401, 'unauthenticated', 'invalid refresh token');
      refreshes++;
      _n++;
      validAccess = 'a$_n';
      validRefresh = 'r$_n';
      // A refresh takes a moment, so concurrent requests overlap it.
      await Future<void>.delayed(const Duration(milliseconds: 10));
      return ok(tokens(validAccess, validRefresh));
    }
    if (r.auth != 'Bearer $validAccess') return error(401, 'unauthenticated', 'invalid token');
    if (r.path == '/v1/customers/me/documents' && r.method == 'POST') {
      return (
        status: 201,
        body: {
          'id': 'd1',
          'doc_type': 'selfie',
          'content_type': 'image/png',
          'size_bytes': 8,
          'sha256': '',
          'uploaded_at': '2026-12-01T10:00:00Z',
        },
      );
    }
    return ok({'branches': <Object>[]});
  }
}

void main() {
  late FakeAuthServer server;
  late FakeAdapter adapter;
  late MemoryStore store;
  late DateTime now;
  late TokenStore tokenStore;
  late int expiredCalls;
  late HttpBankApi api;

  setUp(() async {
    server = FakeAuthServer();
    adapter = FakeAdapter(server.handle);
    store = MemoryStore();
    now = DateTime(2026, 12, 3, 9);
    tokenStore = TokenStore(store, clock: () => now);
    await tokenStore.save(accessToken: 'a1', refreshToken: 'r1', expiresIn: const Duration(minutes: 15));
    expiredCalls = 0;
    api = HttpBankApi(
      baseUrl: 'http://bank.test',
      tokens: tokenStore,
      adapter: adapter,
      onSessionExpired: () => expiredCalls++,
    );
  });

  List<String> paths() => [for (final r in adapter.requests) r.path];

  test('a fresh access token is used as it is', () async {
    await api.branches();
    expect(paths(), ['/v1/branches']);
  });

  test('an access token about to expire is refreshed before the request', () async {
    now = now.add(const Duration(minutes: 14, seconds: 45));
    await api.branches();
    expect(paths(), ['/v1/auth/refresh', '/v1/branches']);
    expect(adapter.requests.last.auth, 'Bearer a2');
    expect(store.values[TokenStore.refreshKey], 'r2', reason: 'the rotated refresh token is kept');
  });

  test('after a restart, the stored refresh token gets a new access token', () async {
    final restarted = TokenStore(store, clock: () => now);
    final api2 = HttpBankApi(baseUrl: 'http://bank.test', tokens: restarted, adapter: adapter);
    expect(await api2.hasSession(), isTrue);
    await api2.branches();
    expect(paths(), ['/v1/auth/refresh', '/v1/branches']);
  });

  test('a 401 refreshes, and retries the request once', () async {
    server.revoke();
    await api.branches();
    expect(paths(), ['/v1/branches', '/v1/auth/refresh', '/v1/branches']);
    expect(adapter.requests.last.auth, 'Bearer a2');
    expect(server.refreshes, 1);
  });

  test('a multipart upload can be retried after a 401', () async {
    server.revoke();
    final doc = await api.uploadDocument(
      DocumentType.selfie,
      const DocumentFile(bytes: [0x89, 0x50, 0x4E, 0x47, 1, 2, 3, 4], filename: 'selfie.png'),
    );
    expect(doc.id, 'd1');
    expect(paths(), ['/v1/customers/me/documents', '/v1/auth/refresh', '/v1/customers/me/documents']);
    expect(adapter.requests.last.text, contains('selfie.png'));
  });

  test('concurrent 401s share one refresh: a refresh token works only once', () async {
    server.revoke();
    await Future.wait([api.branches(), api.branches(), api.branches()]);
    expect(server.refreshes, 1);
    expect(expiredCalls, 0);
    expect(paths().where((p) => p == '/v1/branches'), hasLength(6));
  });

  test('concurrent requests with an expired token share one refresh', () async {
    now = now.add(const Duration(hours: 1));
    await Future.wait([api.branches(), api.branches(), api.branches()]);
    expect(server.refreshes, 1);
    expect(paths().where((p) => p == '/v1/branches'), hasLength(3));
  });

  test('a refused refresh token ends the session', () async {
    server.revoke();
    server.validRefresh = 'someone-else';
    await expectLater(
      api.branches(),
      throwsA(isA<ApiException>().having((e) => e.isUnauthenticated, 'unauthenticated', isTrue)),
    );
    expect(expiredCalls, 1);
    expect(tokenStore.accessToken, isNull);
    expect(store.values, isEmpty);
    expect(await api.hasSession(), isFalse);
  });

  test('a retried request that is still refused is not retried again', () async {
    // The new token is refused too: the server has revoked the user.
    server.revoke();
    final stubborn = FakeAdapter((r) async {
      if (r.path == '/v1/auth/refresh') return server.handle(r);
      return error(401, 'unauthenticated');
    });
    final api2 = HttpBankApi(baseUrl: 'http://bank.test', tokens: tokenStore, adapter: stubborn);
    await expectLater(api2.branches(), throwsA(isA<ApiException>()));
    expect([for (final r in stubborn.requests) r.path], ['/v1/branches', '/v1/auth/refresh', '/v1/branches']);
  });

  test('when the refresh cannot reach the server, the refresh token is kept', () async {
    now = now.add(const Duration(hours: 1));
    final offline = FakeAdapter((r) async => throw Exception('offline'));
    final api2 = HttpBankApi(
      baseUrl: 'http://bank.test',
      tokens: tokenStore,
      adapter: offline,
      onSessionExpired: () => expiredCalls++,
    );
    await expectLater(api2.branches(), throwsA(isA<ApiException>().having((e) => e.isNetwork, 'network', isTrue)));
    expect(expiredCalls, 0);
    expect(store.values[TokenStore.refreshKey], 'r1');
  });
}
