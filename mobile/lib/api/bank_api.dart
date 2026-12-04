import 'package:dio/dio.dart';

import 'api_exception.dart';
import 'auth_interceptor.dart';
import 'models.dart';
import 'token_store.dart';

/// Everything the app asks of the bank. Screens see only this, so tests can
/// give them a fake.
abstract class BankApi {
  /// Whether a refresh token survived the last run: the customer may still
  /// be signed in.
  Future<bool> hasSession();

  Future<void> register(String email, String password);
  Future<void> login(String email, String password);
  Future<void> logout();

  Future<List<Branch>> branches();

  /// The customer's profile, or null if they haven't made one yet.
  Future<Customer?> me();
  Future<Customer> createProfile(CustomerDetails details);
  Future<Customer> updateProfile(CustomerDetails details);

  Future<List<KycDocument>> documents();
  Future<KycDocument> uploadDocument(DocumentType type, DocumentFile file);
  Future<Customer> submitKyc();

  Future<List<Product>> products();
  Future<List<Account>> accounts();
  Future<Account> account(String id);
  Future<Account> openAccount(String productId);
  Future<HistoryPage> history(String accountId, {String? cursor, int limit});
}

/// [BankApi] over HTTP, through the gateway. Every failure is an
/// [ApiException].
class HttpBankApi implements BankApi {
  HttpBankApi({
    required String baseUrl,
    required this.tokens,
    void Function()? onSessionExpired,
    HttpClientAdapter? adapter,
  }) {
    final options = BaseOptions(
      baseUrl: baseUrl,
      connectTimeout: const Duration(seconds: 10),
      receiveTimeout: const Duration(seconds: 30),
      contentType: Headers.jsonContentType,
      responseType: ResponseType.json,
    );
    dio = Dio(options);
    final refreshDio = Dio(options);
    if (adapter != null) {
      dio.httpClientAdapter = adapter;
      refreshDio.httpClientAdapter = adapter;
    }
    dio.interceptors.add(
      AuthInterceptor(tokens: tokens, dio: dio, refreshDio: refreshDio, onSessionExpired: onSessionExpired),
    );
  }

  final TokenStore tokens;
  late final Dio dio;

  /// Sends a request, and turns dio's errors into [ApiException]s.
  Future<T> _call<T>(Future<Response<dynamic>> Function() send, T Function(dynamic data) read) async {
    try {
      final res = await send();
      return read(res.data);
    } on DioException catch (e) {
      throw ApiException.fromDio(e);
    }
  }

  static Map<String, dynamic> _map(dynamic data) => data as Map<String, dynamic>;

  static List<T> _list<T>(dynamic data, String key, T Function(Map<String, dynamic>) f) => [
    for (final e in (_map(data)[key] as List<dynamic>? ?? const [])) f(e as Map<String, dynamic>),
  ];

  @override
  Future<bool> hasSession() async => await tokens.readRefreshToken() != null;

  @override
  Future<void> register(String email, String password) => _call(
    () => dio.post<dynamic>(
      '/v1/auth/register',
      data: {'email': email, 'password': password},
      options: Options(extra: noAuth),
    ),
    (_) {},
  );

  @override
  Future<void> login(String email, String password) async {
    final t = await _call(
      () => dio.post<dynamic>(
        '/v1/auth/login',
        data: {'email': email, 'password': password},
        options: Options(extra: noAuth),
      ),
      (d) => Tokens.fromJson(_map(d)),
    );
    await tokens.save(accessToken: t.accessToken, refreshToken: t.refreshToken, expiresIn: t.expiresIn);
  }

  /// Ends the session on the server too. Signing out always works locally,
  /// even when the server can't be reached.
  @override
  Future<void> logout() async {
    final refreshToken = await tokens.readRefreshToken();
    await tokens.clear();
    if (refreshToken == null) return;
    try {
      await dio.post<dynamic>(
        '/v1/auth/logout',
        data: {'refresh_token': refreshToken},
        options: Options(extra: noAuth),
      );
    } on DioException {
      // The token expires on its own.
    }
  }

  @override
  Future<List<Branch>> branches() =>
      _call(() => dio.get<dynamic>('/v1/branches'), (d) => _list(d, 'branches', Branch.fromJson));

  @override
  Future<Customer?> me() async {
    try {
      return await _call(() => dio.get<dynamic>('/v1/customers/me'), (d) => Customer.fromJson(_map(d)));
    } on ApiException catch (e) {
      if (e.isNotFound) return null;
      rethrow;
    }
  }

  @override
  Future<Customer> createProfile(CustomerDetails details) =>
      _call(() => dio.post<dynamic>('/v1/customers/me', data: details.toJson()), (d) => Customer.fromJson(_map(d)));

  @override
  Future<Customer> updateProfile(CustomerDetails details) =>
      _call(() => dio.patch<dynamic>('/v1/customers/me', data: details.toJson()), (d) => Customer.fromJson(_map(d)));

  @override
  Future<List<KycDocument>> documents() =>
      _call(() => dio.get<dynamic>('/v1/customers/me/documents'), (d) => _list(d, 'documents', KycDocument.fromJson));

  @override
  Future<KycDocument> uploadDocument(DocumentType type, DocumentFile file) => _call(
    () => dio.post<dynamic>(
      '/v1/customers/me/documents',
      data: FormData.fromMap({
        'type': type.wire,
        'file': MultipartFile.fromBytes(
          file.bytes,
          filename: file.filename,
          contentType: DioMediaType.parse(file.contentType),
        ),
      }),
    ),
    (d) => KycDocument.fromJson(_map(d)),
  );

  @override
  Future<Customer> submitKyc() =>
      _call(() => dio.post<dynamic>('/v1/customers/me/kyc/submit'), (d) => Customer.fromJson(_map(d)));

  @override
  Future<List<Product>> products() =>
      _call(() => dio.get<dynamic>('/v1/products'), (d) => _list(d, 'products', Product.fromJson));

  @override
  Future<List<Account>> accounts() =>
      _call(() => dio.get<dynamic>('/v1/accounts'), (d) => _list(d, 'accounts', Account.fromJson));

  @override
  Future<Account> account(String id) =>
      _call(() => dio.get<dynamic>('/v1/accounts/${Uri.encodeComponent(id)}'), (d) => Account.fromJson(_map(d)));

  @override
  Future<Account> openAccount(String productId) =>
      _call(() => dio.post<dynamic>('/v1/accounts', data: {'product_id': productId}), (d) => Account.fromJson(_map(d)));

  @override
  Future<HistoryPage> history(String accountId, {String? cursor, int limit = 20}) => _call(
    () => dio.get<dynamic>(
      '/v1/accounts/${Uri.encodeComponent(accountId)}/transactions',
      queryParameters: {'limit': limit, 'cursor': ?cursor},
    ),
    (d) => HistoryPage.fromJson(_map(d)),
  );
}
