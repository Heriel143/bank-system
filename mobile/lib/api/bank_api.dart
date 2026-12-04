import 'dart:convert';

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

  /// Who has this account number: a masked name, for the customer to check.
  Future<Recipient> lookup(String accountNumber);

  /// Sends money. [idempotencyKey] is one per transfer the customer
  /// confirmed: sent again with the same key, the server answers with the
  /// first transfer rather than making a second.
  Future<Transfer> sendTransfer(String fromAccountId, TransferRequest request, {required String idempotencyKey});

  Future<TransferPage> transfers({String? cursor, int limit});

  Future<List<Beneficiary>> beneficiaries();
  Future<Beneficiary> addBeneficiary(String accountNumber, String nickname);
  Future<void> deleteBeneficiary(String id);

  /// Interest paid and monthly fees, from month-end.
  Future<List<Charge>> charges(String accountId);

  /// [month] is YYYY-MM.
  Future<Statement> statement(String accountId, String month);
  Future<DownloadedFile> statementPdf(String accountId, String month);

  Future<List<LoanProduct>> loanProducts();

  /// What borrowing [amount] (minor units) over [termMonths] would cost.
  Future<LoanQuote> loanQuote(String productId, int amount, int termMonths);

  Future<LoanApplication> applyForLoan(LoanApplicationRequest request);

  /// Withdraws an application before it's approved.
  Future<LoanApplication> cancelLoanApplication(String id);

  Future<MyLoans> myLoans();

  /// A loan with its schedule and postings.
  Future<Loan> loan(String id);

  /// What clears the loan today.
  Future<LoanPayoff> loanPayoff(String id);

  /// Pays toward a loan from its repayment account. [idempotencyKey] is one
  /// per payment the customer confirmed: sent again with the same key, the
  /// server answers with the first payment rather than taking a second.
  Future<Repayment> repayLoan(String loanId, int amount, {required String idempotencyKey});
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

  static String _account(String id) => '/v1/accounts/${Uri.encodeComponent(id)}';

  @override
  Future<Recipient> lookup(String accountNumber) => _call(
    () => dio.get<dynamic>('/v1/accounts/lookup', queryParameters: {'number': accountNumber}),
    (d) => Recipient.fromJson(_map(d)),
  );

  @override
  Future<Transfer> sendTransfer(String fromAccountId, TransferRequest request, {required String idempotencyKey}) =>
      _call(
        () => dio.post<dynamic>(
          '${_account(fromAccountId)}/transfers',
          data: request.toJson(),
          options: Options(headers: {'Idempotency-Key': idempotencyKey}),
        ),
        (d) => Transfer.fromJson(_map(d)),
      );

  @override
  Future<TransferPage> transfers({String? cursor, int limit = 20}) => _call(
    () => dio.get<dynamic>('/v1/transfers', queryParameters: {'limit': limit, 'cursor': ?cursor}),
    (d) => TransferPage.fromJson(_map(d)),
  );

  @override
  Future<List<Beneficiary>> beneficiaries() =>
      _call(() => dio.get<dynamic>('/v1/beneficiaries'), (d) => _list(d, 'beneficiaries', Beneficiary.fromJson));

  @override
  Future<Beneficiary> addBeneficiary(String accountNumber, String nickname) => _call(
    () => dio.post<dynamic>('/v1/beneficiaries', data: {'account_number': accountNumber, 'nickname': nickname}),
    (d) => Beneficiary.fromJson(_map(d)),
  );

  @override
  Future<void> deleteBeneficiary(String id) =>
      _call(() => dio.delete<dynamic>('/v1/beneficiaries/${Uri.encodeComponent(id)}'), (_) {});

  @override
  Future<List<Charge>> charges(String accountId) =>
      _call(() => dio.get<dynamic>('${_account(accountId)}/charges'), (d) => _list(d, 'charges', Charge.fromJson));

  @override
  Future<Statement> statement(String accountId, String month) => _call(
    () => dio.get<dynamic>('${_account(accountId)}/statement', queryParameters: {'month': month, 'format': 'json'}),
    (d) => Statement.fromJson(_map(d)),
  );

  @override
  Future<DownloadedFile> statementPdf(String accountId, String month) async {
    try {
      final res = await dio.get<List<int>>(
        '${_account(accountId)}/statement',
        queryParameters: {'month': month, 'format': 'pdf'},
        options: Options(responseType: ResponseType.bytes),
      );
      return DownloadedFile(
        bytes: res.data ?? const [],
        // The browser hides Content-Disposition from the app, so the name is
        // made here, as the server makes it.
        filename: 'statement-$month.pdf',
        contentType: 'application/pdf',
      );
    } on DioException catch (e) {
      // An error comes back as bytes too: read it as the JSON it is.
      final data = e.response?.data;
      if (data is List<int>) {
        try {
          e.response!.data = jsonDecode(utf8.decode(data));
        } on FormatException {
          // Not JSON: fromDio says so.
        }
      }
      throw ApiException.fromDio(e);
    }
  }

  static String _loan(String id) => '/v1/loans/${Uri.encodeComponent(id)}';

  @override
  Future<List<LoanProduct>> loanProducts() =>
      _call(() => dio.get<dynamic>('/v1/loan-products'), (d) => _list(d, 'products', LoanProduct.fromJson));

  @override
  Future<LoanQuote> loanQuote(String productId, int amount, int termMonths) => _call(
    () => dio.get<dynamic>(
      '/v1/loans/quote',
      queryParameters: {'product': productId, 'amount': amount, 'term': termMonths},
    ),
    (d) => LoanQuote.fromJson(_map(d)),
  );

  @override
  Future<LoanApplication> applyForLoan(LoanApplicationRequest request) => _call(
    () => dio.post<dynamic>('/v1/loans/applications', data: request.toJson()),
    (d) => LoanApplication.fromJson(_map(d)),
  );

  @override
  Future<LoanApplication> cancelLoanApplication(String id) => _call(
    () => dio.post<dynamic>('/v1/loans/applications/${Uri.encodeComponent(id)}/cancel'),
    (d) => LoanApplication.fromJson(_map(d)),
  );

  @override
  Future<MyLoans> myLoans() => _call(() => dio.get<dynamic>('/v1/loans'), (d) => MyLoans.fromJson(_map(d)));

  @override
  Future<Loan> loan(String id) => _call(() => dio.get<dynamic>(_loan(id)), (d) => Loan.fromJson(_map(d)));

  @override
  Future<LoanPayoff> loanPayoff(String id) =>
      _call(() => dio.get<dynamic>('${_loan(id)}/payoff'), (d) => LoanPayoff.fromJson(_map(d)));

  @override
  Future<Repayment> repayLoan(String loanId, int amount, {required String idempotencyKey}) => _call(
    () => dio.post<dynamic>(
      '${_loan(loanId)}/repayments',
      data: {'amount': amount},
      options: Options(headers: {'Idempotency-Key': idempotencyKey}),
    ),
    (d) => Repayment.fromJson(_map(d)),
  );
}
