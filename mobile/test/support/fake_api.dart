import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/bank_api.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/main.dart';
import 'package:kilele_bank/screens/documents_screen.dart';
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

  @override
  Future<List<Account>> accounts() async => List.of(accountsList);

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
  Future<HistoryPage> history(String accountId, {String? cursor, int limit = 20}) async =>
      const HistoryPage(entries: []);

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
  Future<Transfer> sendTransfer(String fromAccountId, TransferRequest request, {required String idempotencyKey}) async {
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
    ],
    child: const KileleApp(),
  );
}
