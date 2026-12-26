import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/util/fees.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/main.dart';
import 'package:kilele_bank/screens/documents_screen.dart';
import 'package:kilele_bank/security/biometrics.dart';
import 'package:kilele_bank/state/providers.dart';
import 'package:kilele_bank/util/save_file.dart';

/// A bank in memory, for widget tests: one customer's journey, with
/// failures to order.
class FakeBankApi implements BankApi {
  bool signedIn = false;
  final registered = <String, String>{};
  Customer? customer;
  final docs = <KycDocument>[];
  final accountsList = <Account>[];
  final calls = <String>[];

  /// Thrown by the next profile save, then cleared.
  ApiException? nextProfileError;

  static const branchList = [
    Branch(id: 'b1', code: 'HQ', name: 'Dar es Salaam HQ', region: 'Dar es Salaam', district: 'Ilala'),
    Branch(id: 'b2', code: 'ARU', name: 'Arusha Branch', region: 'Arusha', district: 'Arusha City'),
  ];

  static const productList = [
    Product(
      id: 'p1',
      code: 'SAV-TZS',
      name: 'Akiba Savings',
      type: 'savings',
      currency: 'TZS',
      minBalance: 1000000,
      dailyWithdrawalLimit: 200000000,
      interestRateBps: 350,
      tipsFee: 150000,
      billFee: 50000,
      cashFee: 100000,
    ),
  ];

  @override
  Future<bool> hasSession() async => signedIn;

  // Signing in with a PIN, on a phone BOT trusts.

  /// This phone, as the store would keep it.
  TrustedDevice? device;

  /// The customer's PIN, and who the phone check matches.
  String pin = '4826';
  ({String name, String account, String phone}) identity = (
    name: 'Baraka Kweka',
    account: '0010000000025',
    phone: '0754000102',
  );

  /// The code the last text carried.
  String lastCode = '';
  int codeTries = 5, pinTries = 5, challengeSeq = 0;
  String? token;
  PhonePurpose? purpose;
  DateTime Function() clock = DateTime.now;

  @override
  Future<TrustedDevice?> trustedDevice() async => device;

  void _trust() => device = TrustedDevice(
    id: 'd${challengeSeq + 1}',
    firstName: device?.firstName ?? '',
    lastName: device?.lastName ?? '',
  );

  @override
  Future<void> signUp(String email, String pin) async {
    calls.add('signUp');
    if (registered.containsKey(email)) {
      throw const ApiException(code: 'conflict', message: 'conflict: email already registered', status: 409);
    }
    registered[email] = pin;
    this.pin = pin;
    signedIn = true;
    _trust();
  }

  static const _mismatch = ApiException(code: 'details_mismatch', message: 'details do not match', status: 422);

  @override
  Future<PhoneChallenge> startPhone({
    required PhonePurpose purpose,
    required String name,
    required String accountNumber,
    required String phone,
  }) async {
    calls.add('startPhone');
    if (name.toLowerCase() != identity.name.toLowerCase() ||
        accountNumber != identity.account ||
        phone.replaceAll(' ', '') != identity.phone) {
      throw _mismatch;
    }
    this.purpose = purpose;
    challengeSeq++;
    lastCode = '${123450 + challengeSeq}';
    codeTries = 5;
    token = null;
    final now = clock();
    return PhoneChallenge(
      id: 'c$challengeSeq',
      maskedPhone: '+255 754 ••• 102',
      expiresAt: now.add(const Duration(minutes: 5)),
      resendAt: now.add(const Duration(seconds: 60)),
    );
  }

  @override
  Future<String> verifyPhone(String challengeId, String code) async {
    calls.add('verifyPhone');
    if (codeTries <= 0) throw const ApiException(code: 'too_many_tries', message: 'too many tries', status: 422);
    if (code != lastCode) {
      codeTries--;
      throw ApiException(code: 'wrong_code', message: 'wrong code', status: 422, details: {'tries_left': codeTries});
    }
    return token = 'phone-token-$challengeSeq';
  }

  @override
  Future<void> completePhone(String phoneToken, {String? pin, String? newPin}) async {
    calls.add('completePhone');
    if (phoneToken != token) throw const ApiException(code: 'code_used', message: 'used', status: 422);
    if (purpose == PhonePurpose.resetPin) {
      this.pin = newPin!;
    } else if (pin != this.pin) {
      codeTries--;
      if (codeTries <= 0) throw const ApiException(code: 'too_many_tries', message: 'too many tries', status: 422);
      throw ApiException(code: 'wrong_pin', message: 'wrong PIN', status: 422, details: {'tries_left': codeTries});
    }
    token = null;
    signedIn = true;
    pinTries = 5;
    _trust();
  }

  @override
  Future<void> pinLogin(String pin) async {
    calls.add('pinLogin');
    if (device == null) throw const ApiException(code: 'device_not_trusted', message: 'not trusted', status: 422);
    _checkPin(pin);
    signedIn = true;
  }

  @override
  Future<void> setPin(String? current, String pin) async {
    calls.add('setPin');
    if (current != null && current != this.pin) {
      throw const ApiException(code: 'wrong_pin', message: 'wrong PIN', status: 422);
    }
    this.pin = pin;
  }

  @override
  Future<void> forgetDevice() async {
    calls.add('forgetDevice');
    device = null;
  }

  // Confirming payments, and the fingerprint.

  /// Whether fingerprint sign-in is on; [finger] is the phone's own check.
  bool biometric = false;
  final finger = FakeBiometrics();

  /// Confirm tokens handed out, and those used, with the key they were used by.
  int confirmSeq = 0;
  final confirms = <String>[];
  final usedConfirms = <String, String>{};

  String _newConfirm(String how) {
    final token = 'confirm-$how-${++confirmSeq}';
    confirms.add(token);
    return token;
  }

  /// As core does: each token once, but again with the same key.
  void _useConfirm(String token, String key) {
    final was = usedConfirms[token];
    if (!confirms.contains(token) || (was != null && was != key)) {
      throw const ApiException(code: 'confirm_required', message: 'confirm with your PIN', status: 422);
    }
    usedConfirms[token] = key;
  }

  /// The PIN check of sign-in and confirm, which count against the phone alike.
  /// Tests that start signed in stand for a phone BOT trusts.
  void _checkPin(String pin) {
    if (device == null && !signedIn) {
      throw const ApiException(code: 'device_not_trusted', message: 'not trusted', status: 422);
    }
    if (pin != this.pin) {
      pinTries--;
      if (pinTries <= 0) {
        device = null;
        biometric = false;
        throw const ApiException(code: 'device_not_trusted', message: 'not trusted', status: 422);
      }
      throw ApiException(code: 'wrong_pin', message: 'wrong PIN', status: 422, details: {'tries_left': pinTries});
    }
    pinTries = 5;
  }

  @override
  Future<String> confirmWithPin(String pin) async {
    calls.add('confirmPin');
    _checkPin(pin);
    return _newConfirm('pin');
  }

  @override
  Future<String> confirmWithBiometric() async {
    calls.add('confirmBiometric');
    if (!biometric) throw const ApiException(code: 'biometric_off', message: 'off', status: 422);
    return _newConfirm('bio');
  }

  @override
  Future<bool> biometricOn() async => device != null && biometric;

  @override
  Future<void> enableBiometric(String pin) async {
    calls.add('enableBiometric');
    if (device == null) throw const ApiException(code: 'device_not_trusted', message: 'not trusted', status: 422);
    _checkPin(pin);
    biometric = true;
  }

  @override
  Future<void> disableBiometric() async {
    calls.add('disableBiometric');
    biometric = false;
  }

  @override
  Future<void> biometricLogin() async {
    calls.add('biometricLogin');
    if (device == null) throw const ApiException(code: 'device_not_trusted', message: 'not trusted', status: 422);
    if (!biometric) throw const ApiException(code: 'biometric_off', message: 'off', status: 422);
    signedIn = true;
  }

  final phoneList = <TrustedPhone>[];

  @override
  Future<List<TrustedPhone>> phones() async => [
    if (device != null)
      TrustedPhone(
        id: device!.id,
        name: 'BOT on Android',
        createdAt: DateTime(2026, 12, 1),
        lastUsedAt: DateTime.now(),
        biometric: biometric,
      ),
    ...phoneList,
  ];

  @override
  Future<void> forgetPhone(String id) async {
    calls.add('forgetPhone:$id');
    phoneList.removeWhere((p) => p.id == id);
  }

  // The inbox.

  final noticeList = <Notice>[];
  int noticeCalls = 0;

  // The support chat.

  String chatStatus = 'assistant';
  bool modelReady = true;
  final chatMessages = <ChatMessage>[
    ChatMessage(
      id: 'g',
      role: ChatRole.assistant,
      text: 'Hi Amina! I\'m BOT. What do you need?',
      at: DateTime(2026, 12, 26),
    ),
  ];
  final chatSent = <String>[];

  /// What each message sent gets back, in turn; then a short default.
  final chatReplies = <List<ChatEvent>>[];

  /// Thrown by the next message sent, then cleared.
  ApiException? nextChatError;

  Conversation get _chat => Conversation(
    id: 'conv1',
    status: chatStatus,
    modelReady: modelReady,
    messages: List.of(chatMessages),
    caseStatus: chatStatus == 'with_person' ? 'open' : null,
  );

  /// A person at the bank answers.
  void staffReply(String text, {String name = 'Neema'}) => chatMessages.add(
    ChatMessage(id: 's${chatMessages.length}', role: ChatRole.staff, text: text, staffName: name, at: DateTime.now()),
  );

  @override
  Future<Conversation> startChat(String locale) async {
    calls.add('startChat $locale');
    return _chat;
  }

  @override
  Stream<ChatEvent> sendChat(String conversationId, String text, {required String idempotencyKey}) async* {
    calls.add('sendChat');
    chatSent.add(text);
    final err = nextChatError;
    if (err != null) {
      nextChatError = null;
      throw err;
    }
    final mine = ChatMessage(id: 'c${chatMessages.length}', role: ChatRole.customer, text: text, at: DateTime.now());
    chatMessages.add(mine);
    yield ChatStarted(mine);
    if (chatStatus == 'with_person') {
      yield ChatDone(mine, toPerson: true);
      return;
    }
    final events = chatReplies.isEmpty
        ? [
            const ChatStatus('Looking at your accounts…'),
            const ChatDelta('All good.'),
            ChatDone(ChatMessage(id: 'a', role: ChatRole.assistant, text: 'All good.', at: DateTime.now())),
          ]
        : chatReplies.removeAt(0);
    for (final e in events) {
      await Future<void>.delayed(Duration.zero);
      if (e is ChatDone && e.message.role == ChatRole.assistant) {
        chatMessages.add(
          ChatMessage(
            id: 'a${chatMessages.length}',
            role: e.message.role,
            text: e.message.text,
            at: e.message.at,
            cards: e.message.cards,
            actions: e.message.actions,
          ),
        );
      }
      yield e;
    }
  }

  @override
  Future<Conversation> askPerson(String conversationId, {String note = ''}) async {
    calls.add('askPerson');
    if (chatStatus != 'with_person') {
      chatStatus = 'with_person';
      chatMessages.add(
        ChatMessage(
          id: 'q${chatMessages.length}',
          role: ChatRole.system,
          text: "You're in the queue. A person from Kilele Bank will reply here.",
          at: DateTime.now(),
        ),
      );
    }
    return _chat;
  }

  @override
  Future<Conversation> endPerson(String conversationId) async {
    calls.add('endPerson');
    chatStatus = 'assistant';
    return _chat;
  }

  @override
  Future<void> closeChat(String conversationId) async {
    calls.add('closeChat');
    chatStatus = 'assistant';
    chatMessages.removeRange(1, chatMessages.length);
  }

  @override
  Future<NoticePage> notices({NoticeKind? kind, String? cursor, int limit = 20}) async {
    noticeCalls++;
    final all = [
      for (final n in noticeList)
        if (kind == null || n.kind == kind) n,
    ];
    final start = cursor == null ? 0 : int.parse(cursor);
    final end = start + limit < all.length ? start + limit : all.length;
    return NoticePage(notices: all.sublist(start, end), nextCursor: end < all.length ? '$end' : null);
  }

  @override
  Future<int> unreadNotices() async => noticeList.where((n) => n.unread).length;

  @override
  Future<void> markNoticesRead() async {
    calls.add('markNoticesRead');
    final now = DateTime.now();
    for (var i = 0; i < noticeList.length; i++) {
      final n = noticeList[i];
      if (n.unread) {
        noticeList[i] = Notice(
          id: n.id,
          kind: n.kind,
          title: n.title,
          body: n.body,
          titleSw: n.titleSw,
          bodySw: n.bodySw,
          at: n.at,
          link: n.link,
          readAt: now,
        );
      }
    }
  }

  @override
  Future<void> rememberName(String firstName, String lastName) async {
    final d = device;
    if (d != null) device = TrustedDevice(id: d.id, firstName: firstName, lastName: lastName);
  }

  @override
  Future<void> register(String email, String password) async {
    calls.add('register');
    if (registered.containsKey(email)) {
      throw const ApiException(code: 'conflict', message: 'conflict: email already registered', status: 409);
    }
    registered[email] = password;
  }

  @override
  Future<void> login(String email, String password) async {
    calls.add('login');
    if (registered[email] != password) {
      throw const ApiException(code: 'unauthenticated', message: 'invalid email or password', status: 401);
    }
    signedIn = true;
  }

  @override
  Future<void> logout() async {
    calls.add('logout');
    signedIn = false;
  }

  @override
  Future<List<Branch>> branches() async => branchList;

  @override
  Future<Customer?> me() async => customer;

  Customer _save(CustomerDetails d) {
    final err = nextProfileError;
    if (err != null) {
      nextProfileError = null;
      throw err;
    }
    return customer = Customer(
      id: 'c1',
      customerNumber: 'KB00000042',
      details: d,
      status: customer?.status ?? CustomerStatus.pendingKyc,
    );
  }

  @override
  Future<Customer> createProfile(CustomerDetails details) async {
    calls.add('createProfile');
    return _save(details);
  }

  @override
  Future<Customer> updateProfile(CustomerDetails details) async {
    calls.add('updateProfile');
    return _save(details);
  }

  @override
  Future<List<KycDocument>> documents() async => List.of(docs);

  @override
  Future<KycDocument> uploadDocument(DocumentType type, DocumentFile file) async {
    calls.add('upload:${type.wire}');
    final d = KycDocument(
      id: 'd${docs.length + 1}',
      type: type,
      contentType: file.contentType,
      sizeBytes: file.bytes.length,
      uploadedAt: DateTime(2026, 12, 3, 9, docs.length),
    );
    docs.add(d);
    return d;
  }

  @override
  Future<Customer> submitKyc() async {
    calls.add('submitKyc');
    final c = customer!;
    return customer = Customer(
      id: c.id,
      customerNumber: c.customerNumber,
      details: c.details,
      status: CustomerStatus.kycSubmitted,
    );
  }

  @override
  Future<List<Product>> products() async => productList;

  /// The next accounts() fails with this, once.
  ApiException? nextAccountsError;

  @override
  Future<List<Account>> accounts() async {
    final err = nextAccountsError;
    if (err != null) {
      nextAccountsError = null;
      throw err;
    }
    return List.of(accountsList);
  }

  @override
  Future<Account> account(String id) async => accountsList.firstWhere((a) => a.id == id);

  @override
  Future<Account> openAccount(String productId) async {
    calls.add('openAccount');
    final a = Account(
      id: 'acc${accountsList.length + 1}',
      accountNumber: '011000001${accountsList.length}',
      product: productList.firstWhere((p) => p.id == productId),
      currency: 'TZS',
      status: 'active',
      balance: 0,
      openedAt: DateTime(2026, 12, 3),
    );
    accountsList.add(a);
    return a;
  }

  @override
  Future<HistoryPage> history(String accountId, {String? cursor, int limit = 20}) async {
    historyCalls++;
    return const HistoryPage(entries: []);
  }

  /// How many times a history page was asked for.
  int historyCalls = 0;

  // Money moving.

  /// Accounts anyone may look up, by number.
  final recipients = <String, Recipient>{};
  final beneficiaryList = <Beneficiary>[];
  final chargesByAccount = <String, List<Charge>>{};
  final transferList = <Transfer>[];

  /// What the next sends do, in turn: a [TransferStatus] to answer with, or
  /// an [ApiException] to throw. When empty, a send is posted.
  final sendOutcomes = <Object>[];

  /// Every send, with the idempotency key it carried.
  final sends = <({String from, TransferRequest request, String key})>[];

  /// The fee the server charges, by product code, to someone else.
  static const fees = {'SAV-TZS': 100000, 'CUR-TZS': 50000};

  Statement? statementToReturn;
  final pdfRequests = <String>[];

  @override
  Future<Recipient> lookup(String accountNumber) async {
    calls.add('lookup:$accountNumber');
    final own = accountsList.where((a) => a.accountNumber == accountNumber).firstOrNull;
    if (own != null) {
      return Recipient(accountNumber: accountNumber, name: 'Amina J.', currency: own.currency, own: true);
    }
    final r = recipients[accountNumber];
    if (r == null) {
      throw const ApiException(
        code: 'invalid_input',
        message: 'invalid input',
        status: 422,
        fields: {'to_account_number': 'no open account in this bank has this number'},
        fieldCodes: {'to_account_number': 'recipient_not_found'},
      );
    }
    return r;
  }

  @override
  Future<Transfer> sendTransfer(
    String fromAccountId,
    TransferRequest request, {
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    _useConfirm(confirmToken, idempotencyKey);
    sends.add((from: fromAccountId, request: request, key: idempotencyKey));
    final outcome = sendOutcomes.isEmpty ? TransferStatus.posted : sendOutcomes.removeAt(0);
    if (outcome is ApiException) throw outcome;
    final from = accountsList.firstWhere((a) => a.id == fromAccountId);
    final own = accountsList.any((a) => a.accountNumber == request.toAccountNumber);
    final t = Transfer(
      id: 't${transferList.length + 1}',
      fromAccountId: from.id,
      fromAccountNumber: from.accountNumber,
      toAccountNumber: request.toAccountNumber,
      toName: recipients[request.toAccountNumber]?.name ?? 'Amina J.',
      amount: request.amount,
      fee: own ? 0 : fees[from.product.code] ?? 0,
      currency: from.currency,
      note: request.note,
      status: outcome as TransferStatus,
      direction: 'sent',
      createdAt: DateTime.utc(2026, 12, 4, 9, transferList.length),
    );
    transferList.insert(0, t);
    final r = request.requestId;
    if (r != null) {
      final i = requestList.indexWhere((m) => m.id == r);
      requestList[i] = requestList[i].withStatus(RequestStatus.paid, transferId: t.id);
    }
    return t;
  }

  // Money requests.

  final requestList = <MoneyRequest>[];
  ApiException? nextRequestError;

  @override
  Future<MoneyRequest> requestMoney({
    required String accountId,
    required String payerAccountNumber,
    required int amount,
    String note = '',
  }) async {
    calls.add('requestMoney:$accountId:$payerAccountNumber:$amount:$note');
    final e = nextRequestError;
    if (e != null) {
      nextRequestError = null;
      throw e;
    }
    final m = MoneyRequest(
      id: 'rq${requestList.length + 1}',
      incoming: false,
      status: RequestStatus.pending,
      amount: amount,
      currency: 'TZS',
      note: note,
      name: recipients[payerAccountNumber]?.name ?? 'Grace M.',
      toAccountNumber: accountsList.firstWhere((a) => a.id == accountId).accountNumber,
      accountId: accountId,
      expiresAt: DateTime.now().add(const Duration(days: 7)),
      createdAt: DateTime.now(),
    );
    requestList.insert(0, m);
    return m;
  }

  @override
  Future<List<MoneyRequest>> moneyRequests() async => List.of(requestList);

  @override
  Future<MoneyRequest> moneyRequest(String id) async => requestList.firstWhere((m) => m.id == id);

  MoneyRequest _requestTo(String id, RequestStatus s) {
    final i = requestList.indexWhere((m) => m.id == id);
    return requestList[i] = requestList[i].withStatus(s);
  }

  @override
  Future<MoneyRequest> declineRequest(String id) async {
    calls.add('declineRequest:$id');
    return _requestTo(id, RequestStatus.declined);
  }

  @override
  Future<MoneyRequest> cancelRequest(String id) async {
    calls.add('cancelRequest:$id');
    return _requestTo(id, RequestStatus.cancelled);
  }

  @override
  Future<TransferPage> transfers({String? cursor, int limit = 20}) async =>
      TransferPage(transfers: List.of(transferList));

  // Payments out of the bank.

  final institutionList = const [
    Institution(code: 'MPESA', kind: 'wallet', name: 'M-Pesa'),
    Institution(code: 'AIRTEL', kind: 'wallet', name: 'Airtel Money'),
    Institution(code: 'CRDB', kind: 'bank', name: 'CRDB Bank'),
    Institution(code: 'NMB', kind: 'bank', name: 'NMB Bank'),
  ];

  /// Who TIPS says has each account, by institution:account.
  final tipsPayees = <String, String>{'MPESA:255712345678': 'Neema Lyimo', 'CRDB:0150123456789': 'Juma Mussa'};

  /// GePG bills, by control number.
  final bills = <String, GepgBill>{};

  final billerList = const [
    Biller(
      code: 'LUKU',
      category: 'electricity',
      name: 'TANESCO LUKU',
      refLabel: 'Meter number',
      refLabelSw: 'Namba ya mita',
      refPattern: r'^\d{11}$',
      minAmount: 500000,
      maxAmount: 100000000,
      givesToken: true,
    ),
    Biller(
      code: 'DAWASA',
      category: 'water',
      name: 'DAWASA',
      refLabel: 'Customer number',
      refLabelSw: 'Namba ya mteja',
      refPattern: r'^\d{6,10}$',
      minAmount: 100000,
      maxAmount: 100000000,
    ),
    Biller(
      code: 'MERCHANT',
      category: 'merchant',
      name: 'Lipa kwa simu merchants',
      refLabel: 'Merchant number',
      refLabelSw: 'Namba ya mfanyabiashara',
      refPattern: r'^\d{6,8}$',
      minAmount: 10000,
      maxAmount: 500000000,
    ),
  ];

  /// What the next payments do: a [PaymentStatus], or an [ApiException] to
  /// throw. When empty, a payment is sent.
  final payOutcomes = <Object>[];
  final pays = <({String from, String kind, String target, String reference, int amount, String key})>[];
  final paymentList = <Payment>[];

  /// Daily limits, by account id.
  final limitsByAccount = <String, List<DailyLimit>>{};

  @override
  Future<List<Institution>> institutions() async => institutionList;

  @override
  Future<TipsPayee> lookupTips(String institution, String account) async {
    calls.add('lookupTips:$institution:$account');
    final digits = account.replaceAll(RegExp(r'\D'), '');
    final name = tipsPayees['$institution:$digits'];
    if (name == null) {
      throw const ApiException(
        code: 'invalid_input',
        message: 'invalid input',
        status: 422,
        fields: {'account': 'no one has this number'},
        fieldCodes: {'account': 'payee_not_found'},
      );
    }
    final inst = institutionList.firstWhere((i) => i.code == institution);
    return TipsPayee(institution: institution, institutionName: inst.name, account: digits, name: name);
  }

  Payment _paid(
    String fromAccountId, {
    required String key,
    required PaymentKind kind,
    required String target,
    required String targetName,
    String reference = '',
    String payeeName = '',
    String description = '',
    required int amount,
    required int fee,
  }) {
    final outcome = payOutcomes.isEmpty ? PaymentStatus.sent : payOutcomes.removeAt(0);
    if (outcome is ApiException) throw outcome;
    final status = outcome as PaymentStatus;
    final from = accountsList.firstWhere((a) => a.id == fromAccountId);
    final p = Payment(
      id: 'p${paymentList.length + 1}',
      kind: kind,
      fromAccountId: from.id,
      fromAccountNumber: from.accountNumber,
      amount: amount,
      fee: fee,
      currency: from.currency,
      target: target,
      targetName: targetName,
      reference: reference,
      payeeName: payeeName,
      description: description,
      status: status,
      receipt: status == PaymentStatus.sent ? 'RCPT${paymentList.length + 1}' : '',
      token: status == PaymentStatus.sent && target == 'LUKU' ? '12345678901234567890' : '',
      createdAt: DateTime.utc(2026, 12, 4, 10, paymentList.length),
    );
    paymentList.insert(0, p);
    return p;
  }

  @override
  Future<Payment> payTips(
    String fromAccountId, {
    required String institution,
    required String account,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    _useConfirm(confirmToken, idempotencyKey);
    pays.add((
      from: fromAccountId,
      kind: 'tips',
      target: institution,
      reference: account,
      amount: amount,
      key: idempotencyKey,
    ));
    final from = accountsList.firstWhere((a) => a.id == fromAccountId);
    return _paid(
      fromAccountId,
      key: idempotencyKey,
      kind: PaymentKind.tips,
      target: institution,
      targetName: institutionList.firstWhere((i) => i.code == institution).name,
      reference: account,
      payeeName: tipsPayees['$institution:$account'] ?? '',
      amount: amount,
      fee: from.product.tipsFee ?? 0,
    );
  }

  @override
  Future<GepgBill> gepgBill(String controlNumber) async {
    calls.add('gepg:$controlNumber');
    final b = bills[controlNumber];
    if (b == null) {
      throw const ApiException(
        code: 'invalid_input',
        message: 'invalid input',
        status: 422,
        fields: {'control_number': 'no bill has this control number'},
        fieldCodes: {'control_number': 'bill_not_found'},
      );
    }
    return b;
  }

  @override
  Future<List<Biller>> billers() async => billerList;

  @override
  Future<BillPayee> lookupBiller(String code, String reference) async {
    calls.add('lookupBiller:$code:$reference');
    if (reference.endsWith('000')) {
      throw const ApiException(
        code: 'invalid_input',
        message: 'invalid input',
        status: 422,
        fields: {'reference': 'not found'},
        fieldCodes: {'reference': 'payee_not_found'},
      );
    }
    return BillPayee(biller: code, reference: reference, name: 'Amina Juma');
  }

  @override
  Future<Payment> payBill(
    String fromAccountId, {
    String? controlNumber,
    String? biller,
    String? reference,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    _useConfirm(confirmToken, idempotencyKey);
    final from = accountsList.firstWhere((a) => a.id == fromAccountId);
    final fee = from.product.billFee ?? 0;
    if (controlNumber != null) {
      final b = bills[controlNumber]!;
      final paid = amount == 0 ? b.due : amount;
      pays.add((
        from: fromAccountId,
        kind: 'gepg',
        target: controlNumber,
        reference: '',
        amount: paid,
        key: idempotencyKey,
      ));
      return _paid(
        fromAccountId,
        key: idempotencyKey,
        kind: PaymentKind.gepg,
        target: controlNumber,
        targetName: b.institution,
        description: b.description,
        amount: paid,
        fee: fee,
      );
    }
    pays.add((
      from: fromAccountId,
      kind: 'biller',
      target: biller!,
      reference: reference!,
      amount: amount,
      key: idempotencyKey,
    ));
    return _paid(
      fromAccountId,
      key: idempotencyKey,
      kind: PaymentKind.biller,
      target: biller,
      targetName: billerList.firstWhere((b) => b.code == biller).name,
      reference: reference,
      payeeName: 'Amina Juma',
      amount: amount,
      fee: fee,
    );
  }

  @override
  Future<PaymentPage> payments({String? cursor, int limit = 20}) async => PaymentPage(payments: List.of(paymentList));

  @override
  Future<Payment> payment(String id) async => paymentList.firstWhere((p) => p.id == id);

  // Standing orders.

  final orderList = <StandingOrder>[];
  final newOrders = <({NewStandingOrder order, String key})>[];

  /// Thrown by the next order set up, then cleared.
  ApiException? nextOrderError;

  @override
  Future<StandingOrder> createStandingOrder(
    NewStandingOrder order, {
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    _useConfirm(confirmToken, idempotencyKey);
    newOrders.add((order: order, key: idempotencyKey));
    final e = nextOrderError;
    if (e != null) {
      nextOrderError = null;
      throw e;
    }
    final from = accountsList.firstWhere((a) => a.id == order.fromAccountId);
    final o = StandingOrder(
      id: 'so${orderList.length + 1}',
      fromAccountId: from.id,
      fromAccountNumber: from.accountNumber,
      kind: order.kind,
      target: order.toAccountNumber ?? order.institution ?? order.biller ?? '',
      targetName: order.institution == null ? '' : institutionList.firstWhere((i) => i.code == order.institution).name,
      reference: order.account ?? order.reference ?? '',
      payeeName: switch (order.kind) {
        OrderKind.transfer => recipients[order.toAccountNumber]?.name ?? 'Grace M.',
        OrderKind.tips => tipsPayees['${order.institution}:${order.account}'] ?? 'Neema Lyimo',
        OrderKind.biller => 'Amina Juma',
      },
      amount: order.amount,
      currency: from.currency,
      note: order.note,
      monthly: order.monthly,
      day: order.day,
      startDate: order.startDate,
      endDate: order.endDate,
      nextRun: order.startDate,
      status: OrderStatus.active,
    );
    orderList.insert(0, o);
    return o;
  }

  @override
  Future<List<StandingOrder>> standingOrders() async => List.of(orderList);

  @override
  Future<StandingOrder> standingOrder(String id) async => orderList.firstWhere((o) => o.id == id);

  StandingOrder _withStatus(String id, OrderStatus status) {
    final i = orderList.indexWhere((o) => o.id == id);
    final o = orderList[i];
    return orderList[i] = StandingOrder(
      id: o.id,
      fromAccountId: o.fromAccountId,
      fromAccountNumber: o.fromAccountNumber,
      kind: o.kind,
      target: o.target,
      targetName: o.targetName,
      reference: o.reference,
      payeeName: o.payeeName,
      amount: o.amount,
      currency: o.currency,
      note: o.note,
      monthly: o.monthly,
      day: o.day,
      startDate: o.startDate,
      endDate: o.endDate,
      nextRun: o.nextRun,
      status: status,
      failures: status == OrderStatus.active ? 0 : o.failures,
      runs: o.runs,
    );
  }

  @override
  Future<StandingOrder> setStandingOrderStatus(String id, OrderStatus status) async {
    calls.add('orderStatus:$id:${status.wire}');
    return _withStatus(id, status);
  }

  @override
  Future<StandingOrder> cancelStandingOrder(String id) async {
    calls.add('cancelOrder:$id');
    return _withStatus(id, OrderStatus.cancelled);
  }

  // Cash codes.

  final withdrawalList = <Withdrawal>[];

  /// Thrown by the next code made, then cleared.
  ApiException? nextWithdrawalError;

  /// When codes are made: their expiry is 30 minutes on.
  DateTime cashNow = DateTime.now();

  static const agentList = [
    CashAgent(id: 'AG-001', isAtm: false, name: 'Mama Upendo Shop', area: 'Kariakoo', region: 'Dar es Salaam'),
    CashAgent(id: 'ATM-001', isAtm: true, name: 'BOT ATM, Samora Avenue', area: 'Posta', region: 'Dar es Salaam'),
    CashAgent(id: 'AG-005', isAtm: false, name: 'Kilimanjaro Traders', area: 'Central Market', region: 'Arusha'),
  ];

  @override
  Future<Withdrawal> createWithdrawal(
    String fromAccountId, {
    required CashPlace place,
    required int amount,
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    _useConfirm(confirmToken, idempotencyKey);
    calls.add('withdraw:$fromAccountId:${place.wire}:$amount');
    final e = nextWithdrawalError;
    if (e != null) {
      nextWithdrawalError = null;
      throw e;
    }
    final from = accountsList.firstWhere((a) => a.id == fromAccountId);
    final w = Withdrawal(
      id: 'w${withdrawalList.length + 1}',
      accountId: from.id,
      place: place,
      amount: amount,
      fee: cashFee(from) ?? 0,
      currency: 'TZS',
      status: WithdrawalStatus.open,
      code: '482915',
      expiresAt: cashNow.add(const Duration(minutes: 30)),
      createdAt: cashNow,
    );
    withdrawalList.insert(0, w);
    return w;
  }

  /// As the server lists them: the code isn't shown again.
  @override
  Future<List<Withdrawal>> withdrawals() async => [
    for (final w in withdrawalList)
      Withdrawal(
        id: w.id,
        accountId: w.accountId,
        place: w.place,
        amount: w.amount,
        fee: w.fee,
        currency: w.currency,
        status: w.status,
        expiresAt: w.expiresAt,
        usedBy: w.usedBy,
        createdAt: w.createdAt,
      ),
  ];

  @override
  Future<Withdrawal> cancelWithdrawal(String id) async {
    calls.add('cancelWithdrawal:$id');
    final i = withdrawalList.indexWhere((w) => w.id == id);
    final w = withdrawalList[i];
    if (!w.waiting) {
      throw const ApiException(
        code: 'code_not_open',
        message: 'this code was used, cancelled or has expired',
        status: 422,
      );
    }
    return withdrawalList[i] = Withdrawal(
      id: w.id,
      accountId: w.accountId,
      place: w.place,
      amount: w.amount,
      fee: w.fee,
      currency: w.currency,
      status: WithdrawalStatus.cancelled,
      expiresAt: w.expiresAt,
      createdAt: w.createdAt,
    );
  }

  @override
  Future<List<CashAgent>> agents([String query = '']) async {
    final q = query.trim().toLowerCase();
    return [
      for (final a in agentList)
        if (q.isEmpty || '${a.name} ${a.area} ${a.region}'.toLowerCase().contains(q)) a,
    ];
  }

  @override
  Future<List<DailyLimit>> limits(String accountId) async =>
      limitsByAccount[accountId] ??
      const [
        DailyLimit(channel: LimitChannel.transfer, limit: 500000000, max: 500000000, used: 0),
        DailyLimit(channel: LimitChannel.tips, limit: 500000000, max: 500000000, used: 0),
        DailyLimit(channel: LimitChannel.bill, limit: 500000000, max: 500000000, used: 0),
      ];

  @override
  Future<List<DailyLimit>> setLimit(String accountId, LimitChannel channel, int limit, {String? confirmToken}) async {
    final now = await limits(accountId);
    final current = now.firstWhere((d) => d.channel == channel);
    if (limit > current.limit) {
      if (confirmToken == null) {
        throw const ApiException(code: 'confirm_required', message: 'confirm with your PIN', status: 422);
      }
      _useConfirm(confirmToken, '');
    }
    calls.add('setLimit:$accountId:${channel.wire}:$limit');
    final next = [
      for (final d in now)
        d.channel == channel ? DailyLimit(channel: channel, limit: limit, max: d.max, used: d.used, own: true) : d,
    ];
    limitsByAccount[accountId] = next;
    return next;
  }

  @override
  Future<List<Beneficiary>> beneficiaries() async => List.of(beneficiaryList);

  @override
  Future<Beneficiary> addBeneficiary(String accountNumber, String nickname) async {
    calls.add('addBeneficiary:$accountNumber:$nickname');
    if (beneficiaryList.any((b) => b.accountNumber == accountNumber)) {
      throw const ApiException(code: 'conflict', message: 'conflict: this account is saved already', status: 409);
    }
    final r = await lookup(accountNumber);
    final b = Beneficiary(
      id: 'ben${beneficiaryList.length + 1}',
      nickname: nickname,
      accountNumber: accountNumber,
      name: r.name,
      currency: r.currency,
    );
    beneficiaryList.add(b);
    return b;
  }

  @override
  Future<void> deleteBeneficiary(String id) async {
    calls.add('deleteBeneficiary:$id');
    beneficiaryList.removeWhere((b) => b.id == id);
  }

  @override
  Future<List<Charge>> charges(String accountId) async => chargesByAccount[accountId] ?? const [];

  @override
  Future<Statement> statement(String accountId, String month) async {
    calls.add('statement:$month');
    final s = statementToReturn!;
    return Statement(
      accountNumber: s.accountNumber,
      customerName: s.customerName,
      productName: s.productName,
      branchName: s.branchName,
      currency: s.currency,
      month: month,
      opening: s.opening,
      moneyIn: s.moneyIn,
      moneyOut: s.moneyOut,
      closing: s.closing,
      lines: s.lines,
    );
  }

  @override
  Future<DownloadedFile> statementPdf(String accountId, String month) async {
    pdfRequests.add('$accountId/$month');
    return DownloadedFile(
      bytes: const [0x25, 0x50, 0x44, 0x46],
      filename: 'statement-$month.pdf',
      contentType: 'application/pdf',
    );
  }

  // Loans.

  static const salaryLoan = LoanProduct(
    id: 'lp-salary',
    code: 'LN-SALARY',
    name: 'Salary Loan',
    currency: 'TZS',
    annualRateBps: 1800,
    minAmount: 10000000,
    maxAmount: 1000000000,
    minTermMonths: 3,
    maxTermMonths: 24,
    processingFeeBps: 100,
    penaltyBps: 200,
    graceDays: 3,
  );

  static const emergencyLoan = LoanProduct(
    id: 'lp-emergency',
    code: 'LN-EMERGENCY',
    name: 'Emergency Loan',
    currency: 'TZS',
    annualRateBps: 2400,
    minAmount: 5000000,
    maxAmount: 100000000,
    minTermMonths: 1,
    maxTermMonths: 6,
    processingFeeBps: 50,
  );

  final loanProductList = <LoanProduct>[emergencyLoan, salaryLoan];
  final applicationList = <LoanApplication>[];
  final loanList = <Loan>[];
  final quotes = <String>[];
  final applications = <LoanApplicationRequest>[];
  LoanPayoff? payoffToReturn;

  /// What the next applications do: an [ApiException] to throw.
  final applyOutcomes = <ApiException>[];

  /// What the next repayments do, in turn: a [RepaymentStatus] to answer
  /// with, or an [ApiException] to throw. When empty, a repayment is posted.
  final repayOutcomes = <Object>[];

  /// Every repayment, with the idempotency key it carried.
  final repayments = <({String loan, int amount, String key})>[];

  /// A quote much as the server makes it: equal instalments on the reducing
  /// balance, a month apart from 4 January 2027.
  static LoanQuote quoteFor(LoanProduct p, int amount, int term) {
    final r = p.annualRateBps / 10000 / 12;
    var pow = 1.0;
    for (var i = 0; i < term; i++) {
      pow *= 1 + r;
    }
    final instalment = (amount * r * pow / (pow - 1)).round();
    var balance = amount;
    var interest = 0;
    final schedule = <ScheduledInstalment>[];
    for (var i = 1; i <= term; i++) {
      final due = (balance * r).round();
      final principal = i == term ? balance : instalment - due;
      balance -= principal;
      interest += due;
      schedule.add(
        ScheduledInstalment(
          number: i,
          dueDate: DateTime(2027, i, 4),
          principal: principal,
          interest: due,
          payment: principal + due,
          balance: balance,
        ),
      );
    }
    final fee = (amount * p.processingFeeBps / 10000).round();
    return LoanQuote(
      product: p,
      amount: amount,
      termMonths: term,
      instalment: instalment,
      totalInterest: interest,
      totalRepaid: amount + interest,
      fee: fee,
      netDisbursed: amount - fee,
      schedule: schedule,
    );
  }

  @override
  Future<List<LoanProduct>> loanProducts() async => List.of(loanProductList);

  @override
  Future<LoanQuote> loanQuote(String productId, int amount, int termMonths) async {
    quotes.add('$productId:$amount:$termMonths');
    final p = loanProductList.firstWhere((x) => x.id == productId);
    if (!p.allowsAmount(amount) || !p.allowsTerm(termMonths)) {
      throw ApiException(
        code: 'invalid_input',
        message: 'invalid input',
        status: 422,
        fields: {
          if (!p.allowsAmount(amount)) 'amount': 'must be between',
          if (!p.allowsTerm(termMonths)) 'term_months': 'must be between',
        },
        fieldCodes: {
          if (!p.allowsAmount(amount)) 'amount': 'out_of_range',
          if (!p.allowsTerm(termMonths)) 'term_months': 'out_of_range',
        },
      );
    }
    return quoteFor(p, amount, termMonths);
  }

  @override
  Future<LoanApplication> applyForLoan(LoanApplicationRequest request) async {
    applications.add(request);
    if (applyOutcomes.isNotEmpty) throw applyOutcomes.removeAt(0);
    final p = loanProductList.firstWhere((x) => x.id == request.productId);
    final a = LoanApplication(
      id: 'la${applicationList.length + 1}',
      number: 'LA000000${applicationList.length + 1}',
      product: p,
      amount: request.amount,
      termMonths: request.termMonths,
      purpose: request.purpose,
      monthlyIncome: request.monthlyIncome,
      repaymentAccountId: request.repaymentAccountId,
      instalment: quoteFor(p, request.amount, request.termMonths).instalment,
      status: LoanApplicationStatus.submitted,
      createdAt: DateTime.utc(2026, 12, 4, 9),
    );
    applicationList.insert(0, a);
    return a;
  }

  @override
  Future<LoanApplication> cancelLoanApplication(String id) async {
    calls.add('cancelApplication:$id');
    final i = applicationList.indexWhere((a) => a.id == id);
    final a = applicationList[i];
    if (!a.status.canCancel) {
      throw const ApiException(code: 'invalid_application_status', message: "can't be cancelled", status: 422);
    }
    return applicationList[i] = LoanApplication(
      id: a.id,
      number: a.number,
      product: a.product,
      amount: a.amount,
      termMonths: a.termMonths,
      purpose: a.purpose,
      monthlyIncome: a.monthlyIncome,
      repaymentAccountId: a.repaymentAccountId,
      instalment: a.instalment,
      status: LoanApplicationStatus.cancelled,
      createdAt: a.createdAt,
    );
  }

  @override
  Future<MyLoans> myLoans() async => MyLoans(applications: List.of(applicationList), loans: List.of(loanList));

  @override
  Future<Loan> loan(String id) async => loanList.firstWhere((x) => x.id == id);

  @override
  Future<LoanPayoff> loanPayoff(String id) async {
    calls.add('payoff:$id');
    return payoffToReturn!;
  }

  @override
  Future<Repayment> repayLoan(
    String loanId,
    int amount, {
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    _useConfirm(confirmToken, idempotencyKey);
    repayments.add((loan: loanId, amount: amount, key: idempotencyKey));
    final outcome = repayOutcomes.isEmpty ? RepaymentStatus.posted : repayOutcomes.removeAt(0);
    if (outcome is ApiException) throw outcome;
    final status = outcome as RepaymentStatus;
    final l = loanList.firstWhere((x) => x.id == loanId);
    final due = l.overdue > 0 ? l.overdue : l.nextDue?.owed ?? 0;
    return Repayment(
      id: 'rp${repayments.length}',
      amount: amount,
      status: status,
      failureReason: status == RepaymentStatus.failed ? 'insufficient_funds' : '',
      prepaid: amount > due ? amount - due : 0,
    );
  }

  // Cards.

  final cardList = <BankCard>[];
  final cardActivity = <String, List<CardPayment>>{};
  int cardSpent = 0, cardLimit = 100000000;

  /// Thrown by the next card change, then cleared.
  ApiException? nextCardError;

  static const _noConfirm = ApiException(code: 'confirm_required', message: 'confirm with your PIN', status: 403);

  ApiException? _takeCardError() {
    final e = nextCardError;
    nextCardError = null;
    return e;
  }

  int _cardSeq = 0;

  BankCard _with(BankCard c, {CardStatus? status, bool? pinSet, bool? pinBlocked}) => BankCard(
    id: c.id,
    accountId: c.accountId,
    accountNumber: c.accountNumber,
    kind: c.kind,
    last4: c.last4,
    expMonth: c.expMonth,
    expYear: c.expYear,
    name: c.name,
    status: status ?? c.status,
    frozen: c.frozen,
    online: c.online,
    contactless: c.contactless,
    abroad: c.abroad,
    pinSet: pinSet ?? c.pinSet,
    pinBlocked: pinBlocked ?? c.pinBlocked,
    branch: c.branch,
    readyOn: c.readyOn,
    fee: c.fee,
  );

  void _put(BankCard c) => cardList[cardList.indexWhere((x) => x.id == c.id)] = c;

  BankCard _issue(String accountId, CardKind kind, String? branchId) {
    _cardSeq = (_cardSeq > cardList.length ? _cardSeq : cardList.length) + 1;
    final physical = kind == CardKind.physical;
    final acc = accountsList.where((a) => a.id == accountId).firstOrNull;
    final c = BankCard(
      id: 'c$_cardSeq',
      accountId: accountId,
      accountNumber: acc?.accountNumber ?? '',
      kind: kind,
      last4: (4820 + _cardSeq).toString(),
      expMonth: 11,
      expYear: physical ? 2030 : 2029,
      name: 'BARAKA K.',
      status: physical ? CardStatus.ordered : CardStatus.active,
      branch: physical ? branchList.firstWhere((b) => b.id == branchId, orElse: () => branchList.first).name : '',
      readyOn: physical ? DateTime(2026, 12, 27) : null,
      fee: physical ? 500000 : 0,
    );
    cardList.insert(0, c);
    return c;
  }

  @override
  Future<List<BankCard>> cards() async => List.of(cardList);

  @override
  Future<CardView> card(String id) async => CardView(
    card: cardList.firstWhere((c) => c.id == id),
    spentToday: cardSpent,
    dailyLimit: cardLimit,
    activity: cardActivity[id] ?? const [],
  );

  @override
  Future<BankCard> newCard({
    required String accountId,
    required CardKind kind,
    String? branchId,
    required String idempotencyKey,
    required String confirmToken,
  }) async {
    calls.add('newCard:${kind.wire}:$accountId:${branchId ?? ''}');
    if (_takeCardError() case final e?) throw e;
    if (cardList.any((c) => c.live && c.accountId == accountId && c.kind == kind)) {
      throw const ApiException(
        code: 'card_exists',
        message: 'this account has a card of this kind already',
        status: 422,
      );
    }
    return _issue(accountId, kind, branchId);
  }

  @override
  Future<BankCard> setCardControls(
    String id, {
    bool? frozen,
    bool? online,
    bool? contactless,
    bool? abroad,
    String? confirmToken,
  }) async {
    calls.add(
      'setCardControls:$id:${[if (frozen != null) 'frozen=$frozen', if (online != null) 'online=$online', if (contactless != null) 'contactless=$contactless', if (abroad != null) 'abroad=$abroad'].join(',')}',
    );
    if (_takeCardError() case final e?) throw e;
    final on = frozen == false || online == true || contactless == true || abroad == true;
    if (on && confirmToken == null) throw _noConfirm;
    final c = cardList
        .firstWhere((c) => c.id == id)
        .copyWith(frozen: frozen, online: online, contactless: contactless, abroad: abroad);
    _put(c);
    return c;
  }

  @override
  Future<CardDetails> revealCard(String id, {required String confirmToken}) async {
    calls.add('revealCard:$id');
    if (_takeCardError() case final e?) throw e;
    final c = cardList.firstWhere((c) => c.id == id);
    return CardDetails(
      pan: '983401000000${c.last4}',
      expMonth: c.expMonth,
      expYear: c.expYear,
      cvv: '714',
      name: c.name,
    );
  }

  void _checkCardPin(String pin) {
    if (pin == '1234' || pin == '1111') {
      throw const ApiException(
        code: 'validation_failed',
        message: 'invalid request',
        status: 422,
        fields: {'pin': 'too easy to guess'},
        fieldCodes: {'pin': 'weak_pin'},
      );
    }
  }

  @override
  Future<BankCard> activateCard(
    String id, {
    required String last4,
    required String pin,
    required String confirmToken,
  }) async {
    calls.add('activateCard:$id:$last4');
    final c = cardList.firstWhere((c) => c.id == id);
    if (c.status != CardStatus.ready) {
      throw const ApiException(code: 'card_not_ready', message: 'not ready', status: 422);
    }
    if (last4 != c.last4) {
      throw const ApiException(code: 'last4_wrong', message: 'those aren\'t the last four digits', status: 422);
    }
    _checkCardPin(pin);
    final done = _with(c, status: CardStatus.active, pinSet: true);
    _put(done);
    return done;
  }

  @override
  Future<BankCard> setCardPin(String id, {required String pin, required String confirmToken}) async {
    calls.add('setCardPin:$id');
    _checkCardPin(pin);
    final c = _with(cardList.firstWhere((c) => c.id == id), pinSet: true, pinBlocked: false);
    _put(c);
    return c;
  }

  @override
  Future<BankCard> replaceCard(String id, {required String idempotencyKey, required String confirmToken}) async {
    calls.add('replaceCard:$id');
    final old = cardList.firstWhere((c) => c.id == id);
    _put(_with(old, status: CardStatus.cancelled));
    return _issue(old.accountId, old.kind, null);
  }

  @override
  Future<BankCard> cancelCard(String id) async {
    calls.add('cancelCard:$id');
    final c = _with(cardList.firstWhere((c) => c.id == id), status: CardStatus.cancelled);
    _put(c);
    return c;
  }
}

/// Keeps the files the app saves, rather than downloading them.
class FakeFileSaver implements FileSaver {
  final saved = <DownloadedFile>[];

  @override
  Future<void> save(DownloadedFile file) async => saved.add(file);
}

/// Hands back a small JPEG, as if the customer took a photo.
class FakePicker implements DocumentPicker {
  int picks = 0;

  @override
  bool get canUseCamera => false;

  @override
  Future<DocumentFile?> pick({required bool camera, required bool selfie}) async {
    picks++;
    return DocumentFile(bytes: const [0xFF, 0xD8, 0xFF, 0xE0, 0, 0], filename: selfie ? 'selfie.jpg' : 'id.jpg');
  }
}

/// The whole app, on [api], with nothing kept between tests.
Widget testApp(FakeBankApi api, {DocumentPicker? picker, MemoryStore? store, FileSaver? saver}) {
  return ProviderScope(
    retry: (_, _) => null,
    overrides: [
      apiProvider.overrideWithValue(api),
      storeProvider.overrideWithValue(store ?? MemoryStore()),
      documentPickerProvider.overrideWithValue(picker ?? FakePicker()),
      fileSaverProvider.overrideWithValue(saver ?? FakeFileSaver()),
      biometricsProvider.overrideWithValue(api.finger),
      cameraScannerProvider.overrideWithValue(false),
    ],
    child: const KileleApp(),
  );
}

/// The phone's fingerprint check, answered by the test.
class FakeBiometrics implements Biometrics {
  bool enrolled = true, matches = true;
  final reasons = <String>[];

  @override
  Future<bool> available() async => enrolled;

  @override
  Future<bool> check(String reason) async {
    reasons.add(reason);
    return enrolled && matches;
  }
}

/// Types [digits] on the PIN pad on screen.
Future<void> typePin(WidgetTester tester, String digits) async {
  for (final d in digits.split('')) {
    await tester.tap(find.byKey(Key('pin-$d')).last);
  }
  await tester.pumpAndSettle();
}

/// When the PIN sheet is up to confirm a payment, types the PIN.
Future<void> confirmPinIfAsked(WidgetTester tester, [String pin = '4826']) async {
  if (find.byKey(const Key('confirm-pin')).evaluate().isEmpty) return;
  await typePin(tester, pin);
}
