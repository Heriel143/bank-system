import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import 'api_exception.dart';
import 'auth_interceptor.dart';
import 'models.dart';
import 'sse.dart';
import 'token_store.dart';

/// Everything the app asks of the bank. Screens see only this, so tests can
/// give them a fake.
abstract class BankApi {
  /// Whether a refresh token survived the last run: the customer may still
  /// be signed in.
  Future<bool> hasSession();

  Future<void> register(String email, String password);
  Future<void> login(String email, String password);

  /// Ends this session. A trusted phone stays trusted: the PIN opens it again.
  Future<void> logout();

  // Signing in with a PIN, on a phone BOT trusts.

  /// This phone, if BOT trusts it.
  Future<TrustedDevice?> trustedDevice();

  /// Opens an account with an email and a PIN, and trusts this phone.
  Future<void> signUp(String email, String pin);

  /// Checks who the customer is, and sends a code to the phone on record.
  Future<PhoneChallenge> startPhone({
    required PhonePurpose purpose,
    required String name,
    required String accountNumber,
    required String phone,
  });

  /// The code from the text: a one-time token for [completePhone].
  Future<String> verifyPhone(String challengeId, String code);

  /// Trusts this phone, with the customer's [pin], or with a [newPin] after
  /// they forgot theirs. Signs them in.
  Future<void> completePhone(String phoneToken, {String? pin, String? newPin});

  /// Signs in on this phone. When BOT no longer trusts it, the error is
  /// device_not_trusted, and the phone is forgotten here too.
  Future<void> pinLogin(String pin);

  /// Changes the PIN: the [current] one first, if there is one.
  Future<void> setPin(String? current, String pin);

  /// Signs this phone out for good: the phone check comes next time.
  Future<void> forgetDevice();

  /// Keeps the customer's name for the PIN screen's greeting.
  Future<void> rememberName(String firstName, String lastName);

  // Confirming payments, and the fingerprint.

  /// A confirm token for one payment, after the customer's [pin]: wrong PINs
  /// count against this phone, as at sign-in.
  Future<String> confirmWithPin(String pin);

  /// A confirm token, after the phone checked the customer's fingerprint.
  Future<String> confirmWithBiometric();

  /// Whether fingerprint sign-in is on, on this phone.
  Future<bool> biometricOn();

  /// Turns fingerprint sign-in on for this phone, after the PIN.
  Future<void> enableBiometric(String pin);

  /// Turns it off: on the server, and here.
  Future<void> disableBiometric();

  /// Signs in with the fingerprint, once the phone has checked it.
  Future<void> biometricLogin();

  /// The customer's trusted phones, the most recently used first.
  Future<List<TrustedPhone>> phones();

  /// Stops trusting one of the customer's other phones.
  Future<void> forgetPhone(String id);

  // The inbox behind the bell.

  Future<NoticePage> notices({NoticeKind? kind, String? cursor, int limit});
  Future<int> unreadNotices();
  Future<void> markNoticesRead();

  // The support chat: BOT Assistant, or a person.

  /// The customer's chat: the open one, or a new one, greeted in [locale].
  Future<Conversation> startChat(String locale);

  /// Sends [text] and streams the answer. [idempotencyKey] is one per message,
  /// kept when it's sent again: it's answered once.
  Stream<ChatEvent> sendChat(String conversationId, String text, {required String idempotencyKey});

  /// Asks a person to answer the chat: opens a support case.
  Future<Conversation> askPerson(String conversationId, {String note = ''});

  /// Back to the assistant: the case closes.
  Future<Conversation> endPerson(String conversationId);

  /// Ends the chat: the next one starts afresh.
  Future<void> closeChat(String conversationId);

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
  Future<Transfer> sendTransfer(
    String fromAccountId,
    TransferRequest request, {
    required String idempotencyKey,
    required String confirmToken,
  });

  Future<TransferPage> transfers({String? cursor, int limit});

  /// Payments out of the bank. The banks and wallets on TIPS, and TIPS's
  /// name check for an account at one of them.
  Future<List<Institution>> institutions();
  Future<TipsPayee> lookupTips(String institution, String account);

  /// Sends over TIPS. Like [sendTransfer], one idempotency key per payment.
  Future<Payment> payTips(
    String fromAccountId, {
    required String institution,
    required String account,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  });

  /// A GePG bill, by its control number.
  Future<GepgBill> gepgBill(String controlNumber);
  Future<List<Biller>> billers();
  Future<BillPayee> lookupBiller(String code, String reference);

  /// Pays a GePG bill ([controlNumber], and [amount] 0 for all of it), or a
  /// biller ([biller] and [reference]).
  Future<Payment> payBill(
    String fromAccountId, {
    String? controlNumber,
    String? biller,
    String? reference,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  });

  Future<PaymentPage> payments({String? cursor, int limit});
  Future<Payment> payment(String id);

  /// An account's daily limits, and changing one. Raising one needs a
  /// [confirmToken]; lowering never does.
  /// A cash code for [amount] at an agent or ATM: the amount and fee are
  /// held at once. One idempotency key per code.
  Future<Withdrawal> createWithdrawal(
    String fromAccountId, {
    required CashPlace place,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  });

  /// Cash codes: waiting ones first, then recent.
  Future<List<Withdrawal>> withdrawals();

  /// Gives a waiting code's money back.
  Future<Withdrawal> cancelWithdrawal(String id);

  /// Debit cards. Getting one, revealing its number, switching it on, its
  /// PIN, replacing it and unfreezing need a [confirmToken]; freezing and
  /// the other switches don't.
  Future<List<BankCard>> cards();
  Future<CardView> card(String id);
  Future<BankCard> newCard({
    required String accountId,
    required CardKind kind,
    String? branchId,
    required String idempotencyKey,
    required String confirmToken,
  });
  Future<BankCard> setCardControls(
    String id, {
    bool? frozen,
    bool? online,
    bool? contactless,
    bool? abroad,
    String? confirmToken,
  });
  Future<CardDetails> revealCard(String id, {required String confirmToken});
  Future<BankCard> activateCard(String id, {required String last4, required String pin, required String confirmToken});
  Future<BankCard> setCardPin(String id, {required String pin, required String confirmToken});
  Future<BankCard> replaceCard(String id, {required String idempotencyKey, required String confirmToken});
  Future<BankCard> cancelCard(String id);

  /// Agents and ATMs whose name or place has [query] in it.
  Future<List<CashAgent>> agents([String query = '']);

  /// Sets up a standing order: the PIN once, for every payment it makes.
  Future<StandingOrder> createStandingOrder(
    NewStandingOrder order, {
    required String idempotencyKey,
    required String confirmToken,
  });
  Future<List<StandingOrder>> standingOrders();

  /// One order, with its last runs.
  Future<StandingOrder> standingOrder(String id);

  /// Pauses ([OrderStatus.paused]) or resumes ([OrderStatus.active]).
  Future<StandingOrder> setStandingOrderStatus(String id, OrderStatus status);
  Future<StandingOrder> cancelStandingOrder(String id);

  /// Asking another BOT customer for money, and answering their asks. None
  /// takes the PIN: paying one is a transfer with its request id.
  Future<MoneyRequest> requestMoney({
    required String accountId,
    required String payerAccountNumber,
    required int amount,
    String note,
  });
  Future<List<MoneyRequest>> moneyRequests();
  Future<MoneyRequest> moneyRequest(String id);
  Future<MoneyRequest> declineRequest(String id);
  Future<MoneyRequest> cancelRequest(String id);

  Future<List<DailyLimit>> limits(String accountId);
  Future<List<DailyLimit>> setLimit(String accountId, LimitChannel channel, int limit, {String? confirmToken});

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
  Future<Repayment> repayLoan(
    String loanId,
    int amount, {
    required String idempotencyKey,
    required String confirmToken,
  });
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

  /// What the customer sees in their list of trusted phones.
  static String deviceLabel() {
    if (kIsWeb) return 'BOT on the web';
    return switch (defaultTargetPlatform) {
      TargetPlatform.android => 'BOT on Android',
      TargetPlatform.iOS => 'BOT on iPhone',
      _ => 'BOT on ${defaultTargetPlatform.name}',
    };
  }

  /// Keeps what a device login returns: the tokens, and the phone's own
  /// credentials.
  Future<void> _deviceLogin(dynamic data) async {
    final m = _map(data);
    final t = Tokens.fromJson(m);
    await tokens.save(accessToken: t.accessToken, refreshToken: t.refreshToken, expiresIn: t.expiresIn);
    if (m['device_id'] is String && m['device_secret'] is String) {
      await tokens.saveDevice(m['device_id'] as String, m['device_secret'] as String);
    }
  }

  Future<void> _postDeviceLogin(String path, Map<String, dynamic> body) async {
    final data = await _call(
      () => dio.post<dynamic>(
        path,
        data: body,
        options: Options(extra: noAuth),
      ),
      (d) => d,
    );
    await _deviceLogin(data);
  }

  @override
  Future<TrustedDevice?> trustedDevice() => tokens.readDevice();

  @override
  Future<void> signUp(String email, String pin) =>
      _postDeviceLogin('/v1/auth/signup', {'email': email, 'pin': pin, 'device_name': deviceLabel()});

  @override
  Future<PhoneChallenge> startPhone({
    required PhonePurpose purpose,
    required String name,
    required String accountNumber,
    required String phone,
  }) => _call(
    () => dio.post<dynamic>(
      '/v1/auth/phone/start',
      data: {'purpose': purpose.wire, 'name': name, 'account_number': accountNumber, 'phone': phone},
      options: Options(extra: noAuth),
    ),
    (d) => PhoneChallenge.fromJson(_map(d)),
  );

  @override
  Future<String> verifyPhone(String challengeId, String code) => _call(
    () => dio.post<dynamic>(
      '/v1/auth/phone/verify',
      data: {'challenge_id': challengeId, 'code': code},
      options: Options(extra: noAuth),
    ),
    (d) => _map(d)['phone_token'] as String,
  );

  @override
  Future<void> completePhone(String phoneToken, {String? pin, String? newPin}) => _postDeviceLogin(
    '/v1/auth/phone/complete',
    {'phone_token': phoneToken, 'pin': ?pin, 'new_pin': ?newPin, 'device_name': deviceLabel()},
  );

  @override
  Future<void> pinLogin(String pin) async {
    final device = await tokens.readDevice();
    final secret = await tokens.readDeviceSecret();
    if (device == null || secret == null) {
      throw const ApiException(code: 'device_not_trusted', message: 'this phone is not trusted', status: 422);
    }
    try {
      await _postDeviceLogin('/v1/auth/pin-login', {'device_id': device.id, 'device_secret': secret, 'pin': pin});
    } on ApiException catch (e) {
      if (e.code == 'device_not_trusted') await tokens.clearDevice();
      rethrow;
    }
  }

  @override
  Future<void> setPin(String? current, String pin) =>
      _call(() => dio.put<dynamic>('/v1/auth/pin', data: {'current_pin': ?current, 'pin': pin}), (_) {});

  @override
  Future<void> forgetDevice() async {
    final device = await tokens.readDevice();
    if (device != null && !tokens.accessExpired) {
      try {
        await dio.delete<dynamic>('/v1/auth/devices/${device.id}');
      } on DioException {
        // Forgotten here all the same: unused, it expires on the server.
      }
    }
    await tokens.clearDevice();
  }

  @override
  Future<void> rememberName(String firstName, String lastName) => tokens.saveName(firstName, lastName);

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
  Future<Transfer> sendTransfer(
    String fromAccountId,
    TransferRequest request, {
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '${_account(fromAccountId)}/transfers',
      data: request.toJson(),
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => Transfer.fromJson(_map(d)),
  );

  @override
  Future<TransferPage> transfers({String? cursor, int limit = 20}) => _call(
    () => dio.get<dynamic>('/v1/transfers', queryParameters: {'limit': limit, 'cursor': ?cursor}),
    (d) => TransferPage.fromJson(_map(d)),
  );

  @override
  Future<List<Institution>> institutions() =>
      _call(() => dio.get<dynamic>('/v1/tips/institutions'), (d) => _list(d, 'institutions', Institution.fromJson));

  @override
  Future<TipsPayee> lookupTips(String institution, String account) => _call(
    () => dio.post<dynamic>('/v1/tips/lookup', data: {'institution': institution, 'account': account}),
    (d) => TipsPayee.fromJson(_map(d)),
  );

  @override
  Future<Payment> payTips(
    String fromAccountId, {
    required String institution,
    required String account,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '${_account(fromAccountId)}/tips',
      data: {'institution': institution, 'account': account, 'amount': amount},
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => Payment.fromJson(_map(d)),
  );

  @override
  Future<GepgBill> gepgBill(String controlNumber) => _call(
    () => dio.get<dynamic>('/v1/gepg/${Uri.encodeComponent(controlNumber)}'),
    (d) => GepgBill.fromJson(_map(d)),
  );

  @override
  Future<List<Biller>> billers() =>
      _call(() => dio.get<dynamic>('/v1/billers'), (d) => _list(d, 'billers', Biller.fromJson));

  @override
  Future<BillPayee> lookupBiller(String code, String reference) => _call(
    () => dio.post<dynamic>('/v1/billers/${Uri.encodeComponent(code)}/lookup', data: {'reference': reference}),
    (d) => BillPayee.fromJson(_map(d)),
  );

  @override
  Future<Payment> payBill(
    String fromAccountId, {
    String? controlNumber,
    String? biller,
    String? reference,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '${_account(fromAccountId)}/bills',
      data: {'control_number': ?controlNumber, 'biller': ?biller, 'reference': ?reference, 'amount': amount},
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => Payment.fromJson(_map(d)),
  );

  @override
  Future<PaymentPage> payments({String? cursor, int limit = 20}) => _call(
    () => dio.get<dynamic>('/v1/payments', queryParameters: {'limit': limit, 'cursor': ?cursor}),
    (d) => PaymentPage.fromJson(_map(d)),
  );

  @override
  Future<Payment> payment(String id) =>
      _call(() => dio.get<dynamic>('/v1/payments/${Uri.encodeComponent(id)}'), (d) => Payment.fromJson(_map(d)));

  @override
  Future<Withdrawal> createWithdrawal(
    String fromAccountId, {
    required CashPlace place,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '${_account(fromAccountId)}/withdrawals',
      data: {'place': place.wire, 'amount': amount},
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => Withdrawal.fromJson(_map(d)),
  );

  @override
  Future<List<Withdrawal>> withdrawals() =>
      _call(() => dio.get<dynamic>('/v1/withdrawals'), (d) => _list(d, 'withdrawals', Withdrawal.fromJson));

  @override
  Future<Withdrawal> cancelWithdrawal(String id) => _call(
    () => dio.delete<dynamic>('/v1/withdrawals/${Uri.encodeComponent(id)}'),
    (d) => Withdrawal.fromJson(_map(d)),
  );

  String _card(String id) => '/v1/cards/${Uri.encodeComponent(id)}';

  @override
  Future<List<BankCard>> cards() =>
      _call(() => dio.get<dynamic>('/v1/cards'), (d) => _list(d, 'cards', BankCard.fromJson));

  @override
  Future<CardView> card(String id) => _call(() => dio.get<dynamic>(_card(id)), (d) => CardView.fromJson(_map(d)));

  @override
  Future<BankCard> newCard({
    required String accountId,
    required CardKind kind,
    String? branchId,
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '/v1/cards',
      data: {'account_id': accountId, 'kind': kind.wire, 'branch_id': ?branchId},
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => BankCard.fromJson(_map(d)),
  );

  @override
  Future<BankCard> setCardControls(
    String id, {
    bool? frozen,
    bool? online,
    bool? contactless,
    bool? abroad,
    String? confirmToken,
  }) => _call(
    () => dio.patch<dynamic>(
      _card(id),
      data: {'frozen': ?frozen, 'online': ?online, 'contactless': ?contactless, 'abroad': ?abroad},
      options: Options(headers: {confirmHeader: ?confirmToken}),
    ),
    (d) => BankCard.fromJson(_map(d)),
  );

  @override
  Future<CardDetails> revealCard(String id, {required String confirmToken}) => _call(
    () => dio.post<dynamic>('${_card(id)}/reveal', options: Options(headers: {confirmHeader: confirmToken})),
    (d) => CardDetails.fromJson(_map(d)),
  );

  @override
  Future<BankCard> activateCard(
    String id, {
    required String last4,
    required String pin,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '${_card(id)}/activate',
      data: {'last4': last4, 'pin': pin},
      options: Options(headers: {confirmHeader: confirmToken}),
    ),
    (d) => BankCard.fromJson(_map(d)),
  );

  @override
  Future<BankCard> setCardPin(String id, {required String pin, required String confirmToken}) => _call(
    () => dio.put<dynamic>(
      '${_card(id)}/pin',
      data: {'pin': pin},
      options: Options(headers: {confirmHeader: confirmToken}),
    ),
    (d) => BankCard.fromJson(_map(d)),
  );

  @override
  Future<BankCard> replaceCard(String id, {required String idempotencyKey, required String confirmToken}) => _call(
    () => dio.post<dynamic>(
      '${_card(id)}/replace',
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => BankCard.fromJson(_map(d)),
  );

  @override
  Future<BankCard> cancelCard(String id) =>
      _call(() => dio.delete<dynamic>(_card(id)), (d) => BankCard.fromJson(_map(d)));

  @override
  Future<List<CashAgent>> agents([String query = '']) => _call(
    () => dio.get<dynamic>('/v1/agents', queryParameters: {'q': query}),
    (d) => _list(d, 'agents', CashAgent.fromJson),
  );

  @override
  Future<StandingOrder> createStandingOrder(
    NewStandingOrder order, {
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '/v1/standing-orders',
      data: order.toJson(),
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => StandingOrder.fromJson(_map(d)),
  );

  @override
  Future<List<StandingOrder>> standingOrders() =>
      _call(() => dio.get<dynamic>('/v1/standing-orders'), (d) => _list(d, 'standing_orders', StandingOrder.fromJson));

  @override
  Future<StandingOrder> standingOrder(String id) => _call(
    () => dio.get<dynamic>('/v1/standing-orders/${Uri.encodeComponent(id)}'),
    (d) => StandingOrder.fromJson(_map(d)),
  );

  @override
  Future<StandingOrder> setStandingOrderStatus(String id, OrderStatus status) => _call(
    () => dio.patch<dynamic>('/v1/standing-orders/${Uri.encodeComponent(id)}', data: {'status': status.wire}),
    (d) => StandingOrder.fromJson(_map(d)),
  );

  @override
  Future<StandingOrder> cancelStandingOrder(String id) => _call(
    () => dio.delete<dynamic>('/v1/standing-orders/${Uri.encodeComponent(id)}'),
    (d) => StandingOrder.fromJson(_map(d)),
  );

  @override
  Future<MoneyRequest> requestMoney({
    required String accountId,
    required String payerAccountNumber,
    required int amount,
    String note = '',
  }) => _call(
    () => dio.post<dynamic>(
      '/v1/requests',
      data: {'account_id': accountId, 'payer_account_number': payerAccountNumber, 'amount': amount, 'note': note},
    ),
    (d) => MoneyRequest.fromJson(_map(d)),
  );

  @override
  Future<List<MoneyRequest>> moneyRequests() => _call(
    () => dio.get<dynamic>('/v1/requests'),
    (d) => [for (final r in (_map(d)['requests'] as List? ?? const [])) MoneyRequest.fromJson(_map(r))],
  );

  @override
  Future<MoneyRequest> moneyRequest(String id) =>
      _call(() => dio.get<dynamic>('/v1/requests/${Uri.encodeComponent(id)}'), (d) => MoneyRequest.fromJson(_map(d)));

  @override
  Future<MoneyRequest> declineRequest(String id) => _call(
    () => dio.post<dynamic>('/v1/requests/${Uri.encodeComponent(id)}/decline'),
    (d) => MoneyRequest.fromJson(_map(d)),
  );

  @override
  Future<MoneyRequest> cancelRequest(String id) => _call(
    () => dio.delete<dynamic>('/v1/requests/${Uri.encodeComponent(id)}'),
    (d) => MoneyRequest.fromJson(_map(d)),
  );

  @override
  Future<List<DailyLimit>> limits(String accountId) =>
      _call(() => dio.get<dynamic>('${_account(accountId)}/limits'), (d) => _list(d, 'limits', DailyLimit.fromJson));

  @override
  Future<List<DailyLimit>> setLimit(String accountId, LimitChannel channel, int limit, {String? confirmToken}) => _call(
    () => dio.put<dynamic>(
      '${_account(accountId)}/limits',
      data: {'channel': channel.wire, 'limit': limit},
      options: Options(headers: {confirmHeader: ?confirmToken}),
    ),
    (d) => _list(d, 'limits', DailyLimit.fromJson),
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
  Future<Repayment> repayLoan(
    String loanId,
    int amount, {
    required String idempotencyKey,
    required String confirmToken,
  }) => _call(
    () => dio.post<dynamic>(
      '${_loan(loanId)}/repayments',
      data: {'amount': amount},
      options: Options(headers: {'Idempotency-Key': idempotencyKey, confirmHeader: confirmToken}),
    ),
    (d) => Repayment.fromJson(_map(d)),
  );

  /// The header a payment's confirm token goes in.
  static const confirmHeader = 'X-Confirm-Token';

  /// This phone's id, or device_not_trusted.
  Future<String> _deviceId() async {
    final device = await tokens.readDevice();
    if (device == null) {
      throw const ApiException(code: 'device_not_trusted', message: 'this phone is not trusted', status: 422);
    }
    return device.id;
  }

  /// Posts to confirm, and forgets what the answer says is gone.
  Future<String> _confirm(Map<String, dynamic> body) async {
    try {
      return await _call(
        () => dio.post<dynamic>('/v1/auth/confirm', data: body),
        (d) => _map(d)['confirm_token'] as String,
      );
    } on ApiException catch (e) {
      if (e.code == 'device_not_trusted') await tokens.clearDevice();
      if (e.code == 'biometric_off') await tokens.clearBiometric();
      rethrow;
    }
  }

  @override
  Future<String> confirmWithPin(String pin) async => _confirm({'device_id': await _deviceId(), 'pin': pin});

  @override
  Future<String> confirmWithBiometric() async {
    final secret = await tokens.readBiometricSecret();
    if (secret == null) throw const ApiException(code: 'biometric_off', message: 'fingerprint is off', status: 422);
    return _confirm({'device_id': await _deviceId(), 'biometric_secret': secret});
  }

  @override
  Future<bool> biometricOn() async => await tokens.readDevice() != null && await tokens.readBiometricSecret() != null;

  @override
  Future<void> enableBiometric(String pin) async {
    final id = await _deviceId();
    try {
      final secret = await _call(
        () => dio.post<dynamic>('/v1/auth/devices/$id/biometric', data: {'pin': pin}),
        (d) => _map(d)['biometric_secret'] as String,
      );
      await tokens.saveBiometricSecret(secret);
    } on ApiException catch (e) {
      if (e.code == 'device_not_trusted') await tokens.clearDevice();
      rethrow;
    }
  }

  @override
  Future<void> disableBiometric() async {
    final id = await _deviceId();
    await tokens.clearBiometric();
    try {
      await dio.delete<dynamic>('/v1/auth/devices/$id/biometric');
    } on DioException {
      // Off here all the same: without its secret, nobody can use it.
    }
  }

  @override
  Future<void> biometricLogin() async {
    final device = await tokens.readDevice();
    final secret = await tokens.readDeviceSecret();
    final bio = await tokens.readBiometricSecret();
    if (device == null || secret == null) {
      throw const ApiException(code: 'device_not_trusted', message: 'this phone is not trusted', status: 422);
    }
    if (bio == null) throw const ApiException(code: 'biometric_off', message: 'fingerprint is off', status: 422);
    try {
      await _postDeviceLogin('/v1/auth/biometric-login', {
        'device_id': device.id,
        'device_secret': secret,
        'biometric_secret': bio,
      });
    } on ApiException catch (e) {
      if (e.code == 'device_not_trusted') await tokens.clearDevice();
      if (e.code == 'biometric_off') await tokens.clearBiometric();
      rethrow;
    }
  }

  @override
  Future<List<TrustedPhone>> phones() =>
      _call(() => dio.get<dynamic>('/v1/auth/devices'), (d) => _list(d, 'devices', TrustedPhone.fromJson));

  @override
  Future<void> forgetPhone(String id) => _call(() => dio.delete<dynamic>('/v1/auth/devices/$id'), (_) {});

  @override
  Future<NoticePage> notices({NoticeKind? kind, String? cursor, int limit = 20}) => _call(
    () => dio.get<dynamic>(
      '/v1/notifications',
      queryParameters: {'limit': limit, 'kind': ?kind?.wire, 'cursor': ?cursor},
    ),
    (d) => NoticePage.fromJson(_map(d)),
  );

  @override
  Future<int> unreadNotices() =>
      _call(() => dio.get<dynamic>('/v1/notifications/unread-count'), (d) => (_map(d)['unread'] as num?)?.toInt() ?? 0);

  @override
  Future<void> markNoticesRead() =>
      _call(() => dio.post<dynamic>('/v1/notifications/read', data: {'all': true}), (_) {});

  @override
  Future<Conversation> startChat(String locale) => _call(
    () => dio.post<dynamic>('/v1/assistant/conversations', data: {'locale': locale}),
    (d) => Conversation.fromJson(_map(d)),
  );

  @override
  Stream<ChatEvent> sendChat(String conversationId, String text, {required String idempotencyKey}) async* {
    final Response<ResponseBody> res;
    try {
      res = await dio.post<ResponseBody>(
        '/v1/assistant/conversations/$conversationId/messages',
        data: {'text': text},
        options: Options(
          responseType: ResponseType.stream,
          headers: {'Idempotency-Key': idempotencyKey, 'Accept': 'text/event-stream'},
          // A minute of thinking, at most; events come well before that.
          receiveTimeout: const Duration(seconds: 95),
        ),
      );
    } on DioException catch (e) {
      throw await _streamError(e);
    }
    try {
      yield* chatEvents(res.data!.stream);
    } on DioException catch (e) {
      throw ApiException.fromDio(e);
    }
  }

  /// An error answered to a streamed request: its body is still a stream.
  static Future<ApiException> _streamError(DioException e) async {
    final r = e.response;
    if (r?.data is! ResponseBody) return ApiException.fromDio(e);
    Object? data;
    try {
      final bytes = await (r!.data as ResponseBody).stream.fold<List<int>>([], (a, b) => a..addAll(b));
      data = jsonDecode(utf8.decode(bytes));
    } on Object {
      data = null;
    }
    return ApiException.fromDio(
      DioException(
        requestOptions: e.requestOptions,
        type: e.type,
        response: Response<dynamic>(requestOptions: e.requestOptions, statusCode: r!.statusCode, data: data),
      ),
    );
  }

  @override
  Future<Conversation> askPerson(String conversationId, {String note = ''}) => _call(
    () => dio.post<dynamic>('/v1/assistant/conversations/$conversationId/person', data: {'note': note}),
    (d) => Conversation.fromJson(_map(d)),
  );

  @override
  Future<Conversation> endPerson(String conversationId) => _call(
    () => dio.post<dynamic>('/v1/assistant/conversations/$conversationId/end'),
    (d) => Conversation.fromJson(_map(d)),
  );

  @override
  Future<void> closeChat(String conversationId) =>
      _call(() => dio.delete<dynamic>('/v1/assistant/conversations/$conversationId'), (_) {});
}
