import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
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
    return t;
  }

  @override
  Future<TransferPage> transfers({String? cursor, int limit = 20}) async =>
      TransferPage(transfers: List.of(transferList));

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
