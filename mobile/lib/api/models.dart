// The API's JSON shapes, as the app uses them. Money is always an integer
// number of minor units (cents): never a double.

/// What /v1/auth/login and /v1/auth/refresh return: an OAuth 2.0 token response.
class Tokens {
  const Tokens({required this.accessToken, required this.refreshToken, required this.expiresIn});

  factory Tokens.fromJson(Map<String, dynamic> json) => Tokens(
    accessToken: json['access_token'] as String,
    refreshToken: json['refresh_token'] as String,
    expiresIn: Duration(seconds: (json['expires_in'] as num?)?.toInt() ?? 900),
  );

  final String accessToken;
  final String refreshToken;
  final Duration expiresIn;
}

class Branch {
  const Branch({
    required this.id,
    required this.code,
    required this.name,
    required this.region,
    required this.district,
    this.address = '',
  });

  factory Branch.fromJson(Map<String, dynamic> json) => Branch(
    id: json['id'] as String,
    code: json['code'] as String? ?? '',
    name: json['name'] as String,
    region: json['region'] as String? ?? '',
    district: json['district'] as String? ?? '',
    address: json['address'] as String? ?? '',
  );

  final String id;
  final String code;
  final String name;
  final String region;
  final String district;
  final String address;
}

/// A customer's status: where they are in onboarding.
enum CustomerStatus {
  pendingKyc('pending_kyc'),
  kycSubmitted('kyc_submitted'),
  active('active'),
  rejected('rejected'),
  suspended('suspended'),
  closed('closed'),
  unknown('');

  const CustomerStatus(this.wire);
  final String wire;

  static CustomerStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);

  /// The customer may still change their details and documents.
  bool get canEdit => this == pendingKyc || this == rejected;
}

/// What a customer tells the bank about themselves: the body of
/// POST and PATCH /v1/customers/me. PATCH replaces every field.
class CustomerDetails {
  const CustomerDetails({
    required this.firstName,
    this.middleName = '',
    required this.lastName,
    required this.dateOfBirth,
    required this.gender,
    required this.phone,
    this.nationality = 'TZ',
    this.nidaNumber = '',
    required this.region,
    required this.district,
    required this.street,
    this.occupation = '',
    required this.homeBranchId,
  });

  final String firstName;
  final String middleName;
  final String lastName;
  final String dateOfBirth; // YYYY-MM-DD
  final String gender; // female or male
  final String phone;
  final String nationality;
  final String nidaNumber;
  final String region;
  final String district;
  final String street;
  final String occupation;
  final String homeBranchId;

  // The server refuses unknown fields, so this is exactly its shape.
  Map<String, dynamic> toJson() => {
    'first_name': firstName,
    'middle_name': middleName,
    'last_name': lastName,
    'date_of_birth': dateOfBirth,
    'gender': gender,
    'phone': phone,
    'nationality': nationality,
    'nida_number': nidaNumber,
    'region': region,
    'district': district,
    'street': street,
    'occupation': occupation,
    'home_branch_id': homeBranchId,
  };
}

/// The bank's latest KYC decision on a customer, as they may see it.
class KycReview {
  const KycReview({required this.decision, this.reason = '', required this.decidedAt});

  factory KycReview.fromJson(Map<String, dynamic> json) => KycReview(
    decision: json['decision'] as String? ?? '',
    reason: json['reason'] as String? ?? '',
    decidedAt: DateTime.parse(json['decided_at'] as String),
  );

  final String decision; // approved, rejected or more_info
  final String reason;
  final DateTime decidedAt;

  bool get isMoreInfo => decision == 'more_info';
}

class Customer {
  const Customer({
    required this.id,
    required this.customerNumber,
    required this.details,
    required this.status,
    this.latestReview,
  });

  factory Customer.fromJson(Map<String, dynamic> json) => Customer(
    id: json['id'] as String,
    customerNumber: json['customer_number'] as String? ?? '',
    status: CustomerStatus.parse(json['status'] as String?),
    latestReview: json['latest_review'] is Map<String, dynamic>
        ? KycReview.fromJson(json['latest_review'] as Map<String, dynamic>)
        : null,
    details: CustomerDetails(
      firstName: json['first_name'] as String? ?? '',
      middleName: json['middle_name'] as String? ?? '',
      lastName: json['last_name'] as String? ?? '',
      dateOfBirth: json['date_of_birth'] as String? ?? '',
      gender: json['gender'] as String? ?? '',
      phone: json['phone'] as String? ?? '',
      nationality: json['nationality'] as String? ?? 'TZ',
      nidaNumber: json['nida_number'] as String? ?? '',
      region: json['region'] as String? ?? '',
      district: json['district'] as String? ?? '',
      street: json['street'] as String? ?? '',
      occupation: json['occupation'] as String? ?? '',
      homeBranchId: json['home_branch_id'] as String? ?? '',
    ),
  );

  final String id;
  final String customerNumber;
  final CustomerDetails details;
  final CustomerStatus status;

  /// Only GET /v1/customers/me has it, and only after a decision.
  final KycReview? latestReview;

  /// Sent back to the customer to add what's missing: still pending_kyc,
  /// but not new.
  bool get askedForMore => status == CustomerStatus.pendingKyc && (latestReview?.isMoreInfo ?? false);
}

/// The kinds of KYC document the bank accepts.
enum DocumentType {
  nationalId('national_id'),
  passport('passport'),
  drivingLicence('driving_licence'),
  selfie('selfie'),
  proofOfAddress('proof_of_address');

  const DocumentType(this.wire);
  final String wire;

  static DocumentType? parse(String? s) {
    for (final v in values) {
      if (v.wire == s) return v;
    }
    return null;
  }

  /// Documents that prove who someone is: KYC needs one of these.
  static const identity = [nationalId, passport, drivingLicence];
}

class KycDocument {
  const KycDocument({
    required this.id,
    required this.type,
    required this.contentType,
    required this.sizeBytes,
    required this.uploadedAt,
  });

  factory KycDocument.fromJson(Map<String, dynamic> json) => KycDocument(
    id: json['id'] as String,
    type: DocumentType.parse(json['doc_type'] as String?),
    contentType: json['content_type'] as String? ?? '',
    sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
    uploadedAt: DateTime.parse(json['uploaded_at'] as String),
  );

  final String id;
  final DocumentType? type;
  final String contentType;
  final int sizeBytes;
  final DateTime uploadedAt;
}

class Product {
  const Product({
    required this.id,
    required this.code,
    required this.name,
    required this.type,
    required this.currency,
    required this.minBalance,
    required this.dailyWithdrawalLimit,
    required this.interestRateBps,
    this.transferFee,
    this.tipsFee,
    this.billFee,
    this.cashFee,
    this.cardFee,
  });

  factory Product.fromJson(Map<String, dynamic> json) => Product(
    id: json['id'] as String,
    code: json['code'] as String? ?? '',
    name: json['name'] as String,
    type: json['type'] as String? ?? '',
    currency: json['currency'] as String,
    minBalance: (json['min_balance'] as num?)?.toInt() ?? 0,
    dailyWithdrawalLimit: (json['daily_withdrawal_limit'] as num?)?.toInt() ?? 0,
    interestRateBps: (json['interest_rate_bps'] as num?)?.toInt() ?? 0,
    transferFee: (json['transfer_fee'] as num?)?.toInt(),
    tipsFee: (json['tips_fee'] as num?)?.toInt(),
    billFee: (json['bill_fee'] as num?)?.toInt(),
    cashFee: (json['cash_fee'] as num?)?.toInt(),
    cardFee: (json['card_fee'] as num?)?.toInt(),
  );

  final String id;
  final String code;
  final String name;
  final String type; // savings or current
  final String currency;
  final int minBalance;
  final int dailyWithdrawalLimit;
  final int interestRateBps; // 1 bps = 0.01%

  /// The fee for sending to someone else, in minor units, if the server
  /// said. It doesn't yet: see `transferFee` in util/fees.dart.
  final int? transferFee;

  /// The fee to send to another bank or a phone wallet over TIPS, and to pay
  /// a bill; null when this account can't (US dollar accounts).
  final int? tipsFee;
  final int? billFee;

  /// The fee to take cash out at an agent or ATM with a code; null when
  /// this account can't.
  final int? cashFee;

  /// What a physical card costs; null when this account can't have cards.
  final int? cardFee;
}

class Account {
  const Account({
    required this.id,
    required this.accountNumber,
    required this.product,
    required this.currency,
    required this.status,
    required this.openedAt,
    this.balance,
  });

  factory Account.fromJson(Map<String, dynamic> json) => Account(
    id: json['id'] as String,
    accountNumber: json['account_number'] as String,
    product: Product.fromJson(json['product'] as Map<String, dynamic>),
    currency: json['currency'] as String,
    status: json['status'] as String? ?? '',
    balance: (json['balance'] as num?)?.toInt(),
    openedAt: DateTime.parse(json['opened_at'] as String),
  );

  final String id;
  final String accountNumber;
  final Product product;
  final String currency;
  final String status; // active, frozen or closed
  final int? balance; // minor units; absent if the ledger couldn't say
  final DateTime openedAt;
}

/// One line of an account's history.
class Entry {
  const Entry({
    required this.id,
    required this.description,
    required this.direction,
    required this.amount,
    required this.currency,
    required this.at,
    this.pending = false,
  });

  factory Entry.fromJson(Map<String, dynamic> json) => Entry(
    id: (json['id'] as num).toInt(),
    description: json['description'] as String? ?? '',
    direction: json['direction'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    currency: json['currency'] as String,
    at: DateTime.parse(json['at'] as String),
    pending: json['pending'] as bool? ?? false,
  );

  final int id;
  final String description;
  final String direction; // credit: money in; debit: money out
  final int amount; // minor units, always positive
  final String currency;
  final DateTime at;

  /// A card payment the network hasn't settled yet: the money is held.
  final bool pending;

  bool get isCredit => direction == 'credit';
}

/// A page of history, newest first. [nextCursor] is null on the last page.
class HistoryPage {
  const HistoryPage({required this.entries, this.nextCursor});

  factory HistoryPage.fromJson(Map<String, dynamic> json) => HistoryPage(
    entries: [
      for (final e in (json['entries'] as List<dynamic>? ?? const [])) Entry.fromJson(e as Map<String, dynamic>),
    ],
    nextCursor: switch (json['next_cursor']) {
      final String s when s.isNotEmpty => s,
      _ => null,
    },
  );

  final List<Entry> entries;
  final String? nextCursor;
}

/// A picture or scan to upload as a KYC document.
class DocumentFile {
  const DocumentFile({required this.bytes, required this.filename});

  final List<int> bytes;
  final String filename;

  static const maxBytes = 5 << 20; // 5 MiB, as the server allows

  bool get tooLarge => bytes.length > maxBytes;

  /// The media type, from the bytes as the server reads them, or else the
  /// file name: a picker may resize a PNG into a JPEG and keep the name.
  String get contentType {
    bool starts(List<int> magic) =>
        bytes.length >= magic.length && [for (var i = 0; i < magic.length; i++) bytes[i]].join(',') == magic.join(',');
    if (starts([0xFF, 0xD8, 0xFF])) return 'image/jpeg';
    if (starts([0x89, 0x50, 0x4E, 0x47])) return 'image/png';
    if (starts([0x25, 0x50, 0x44, 0x46])) return 'application/pdf'; // %PDF
    return switch (filename.split('.').last.toLowerCase()) {
      'png' => 'image/png',
      'pdf' => 'application/pdf',
      _ => 'image/jpeg',
    };
  }
}

// Phase 3: money moving.

/// A transfer's status.
enum TransferStatus {
  pendingReview('pending_review'),
  posting('posting'),
  posted('posted'),
  rejected('rejected'),
  failed('failed'),
  unknown('');

  const TransferStatus(this.wire);
  final String wire;

  static TransferStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

/// A transfer, as the customer sees it: sent by them, or received.
class Transfer {
  const Transfer({
    required this.id,
    required this.fromAccountId,
    required this.fromAccountNumber,
    required this.toAccountNumber,
    this.toName = '',
    required this.amount,
    required this.fee,
    required this.currency,
    this.note = '',
    required this.status,
    required this.direction,
    this.decisionReason = '',
    this.failureReason = '',
    required this.createdAt,
    this.postedAt,
  });

  factory Transfer.fromJson(Map<String, dynamic> json) => Transfer(
    id: json['id'] as String,
    fromAccountId: json['from_account_id'] as String? ?? '',
    fromAccountNumber: json['from_account_number'] as String? ?? '',
    toAccountNumber: json['to_account_number'] as String? ?? '',
    toName: json['to_name'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    fee: (json['fee'] as num?)?.toInt() ?? 0,
    currency: json['currency'] as String,
    note: json['note'] as String? ?? '',
    status: TransferStatus.parse(json['status'] as String?),
    direction: json['direction'] as String? ?? 'sent',
    decisionReason: json['decision_reason'] as String? ?? '',
    failureReason: json['failure_reason'] as String? ?? '',
    createdAt: DateTime.parse(json['created_at'] as String),
    postedAt: json['posted_at'] == null ? null : DateTime.parse(json['posted_at'] as String),
  );

  final String id;
  final String fromAccountId;
  final String fromAccountNumber;
  final String toAccountNumber;
  final String toName; // masked: Grace M.
  final int amount; // minor units
  final int fee; // minor units; 0 for the recipient
  final String currency;
  final String note;
  final TransferStatus status;
  final String direction; // sent or received
  final String decisionReason;
  final String failureReason;
  final DateTime createdAt;
  final DateTime? postedAt;

  bool get isReceived => direction == 'received';
  int get total => amount + fee;
}

/// A page of transfers, newest first. [nextCursor] is null on the last page.
class TransferPage {
  const TransferPage({required this.transfers, this.nextCursor});

  factory TransferPage.fromJson(Map<String, dynamic> json) => TransferPage(
    transfers: [
      for (final e in (json['transfers'] as List<dynamic>? ?? const [])) Transfer.fromJson(e as Map<String, dynamic>),
    ],
    nextCursor: switch (json['next_cursor']) {
      final String s when s.isNotEmpty => s,
      _ => null,
    },
  );

  final List<Transfer> transfers;
  final String? nextCursor;
}

/// What a customer asks to send: the body of POST /v1/accounts/{id}/transfers.
class TransferRequest {
  const TransferRequest({required this.toAccountNumber, required this.amount, this.note = '', this.requestId});

  final String toAccountNumber;
  final int amount; // minor units
  final String note;

  /// The money request this pays, if any.
  final String? requestId;

  Map<String, dynamic> toJson() => {
    'to_account_number': toAccountNumber,
    'amount': amount,
    'note': note,
    'request_id': ?requestId,
  };
}

/// What GET /v1/accounts/lookup tells a sender about an account.
class Recipient {
  const Recipient({required this.accountNumber, required this.name, required this.currency, this.own = false});

  factory Recipient.fromJson(Map<String, dynamic> json) => Recipient(
    accountNumber: json['account_number'] as String,
    name: json['name'] as String? ?? '',
    currency: json['currency'] as String,
    own: json['own'] as bool? ?? false,
  );

  final String accountNumber;
  final String name; // masked: Grace M.
  final String currency;
  final bool own; // one of the customer's own accounts
}

/// A saved recipient.
class Beneficiary {
  const Beneficiary({
    required this.id,
    required this.nickname,
    required this.accountNumber,
    required this.name,
    required this.currency,
    this.available = true,
  });

  factory Beneficiary.fromJson(Map<String, dynamic> json) => Beneficiary(
    id: json['id'] as String,
    nickname: json['nickname'] as String? ?? '',
    accountNumber: json['account_number'] as String,
    name: json['name'] as String? ?? '',
    currency: json['currency'] as String? ?? '',
    available: json['available'] as bool? ?? true,
  );

  final String id;
  final String nickname;
  final String accountNumber;
  final String name; // masked
  final String currency;
  final bool available; // the account can receive money now
}

/// A month-end charge on an account: interest paid, or a monthly fee.
class Charge {
  const Charge({
    required this.id,
    required this.period,
    required this.kind,
    required this.gross,
    required this.tax,
    required this.net,
    required this.status,
  });

  factory Charge.fromJson(Map<String, dynamic> json) => Charge(
    id: json['id'] as String,
    period: json['period'] as String? ?? '',
    kind: json['kind'] as String? ?? '',
    gross: (json['gross'] as num?)?.toInt() ?? 0,
    tax: (json['tax'] as num?)?.toInt() ?? 0,
    net: (json['net'] as num?)?.toInt() ?? 0,
    status: json['status'] as String? ?? '',
  );

  final String id;
  final String period; // YYYY-MM
  final String kind; // interest or monthly_fee
  final int gross;
  final int tax; // withheld from interest
  final int net;
  final String status; // posted, or not (yet) paid

  bool get isInterest => kind == 'interest';
  bool get isFee => kind == 'monthly_fee';
  bool get isPosted => status == 'posted';
}

/// One line of a statement: [amount] is signed, money in positive.
class StatementLine {
  const StatementLine({required this.description, required this.amount, required this.balance, required this.at});

  factory StatementLine.fromJson(Map<String, dynamic> json) => StatementLine(
    description: json['description'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    balance: (json['balance'] as num).toInt(),
    at: DateTime.parse(json['at'] as String),
  );

  final String description;
  final int amount;
  final int balance;
  final DateTime at;
}

/// An account's statement for a month.
class Statement {
  const Statement({
    required this.accountNumber,
    required this.customerName,
    required this.productName,
    required this.branchName,
    required this.currency,
    required this.month,
    required this.opening,
    required this.moneyIn,
    required this.moneyOut,
    required this.closing,
    required this.lines,
    this.truncated = false,
  });

  factory Statement.fromJson(Map<String, dynamic> json) => Statement(
    accountNumber: json['account_number'] as String? ?? '',
    customerName: json['customer_name'] as String? ?? '',
    productName: json['product_name'] as String? ?? '',
    branchName: json['branch_name'] as String? ?? '',
    currency: json['currency'] as String,
    month: json['month'] as String? ?? '',
    opening: (json['opening'] as num?)?.toInt() ?? 0,
    moneyIn: (json['money_in'] as num?)?.toInt() ?? 0,
    moneyOut: (json['money_out'] as num?)?.toInt() ?? 0,
    closing: (json['closing'] as num?)?.toInt() ?? 0,
    lines: [
      for (final e in (json['lines'] as List<dynamic>? ?? const [])) StatementLine.fromJson(e as Map<String, dynamic>),
    ],
    truncated: json['truncated'] as bool? ?? false,
  );

  final String accountNumber;
  final String customerName;
  final String productName;
  final String branchName;
  final String currency;
  final String month; // YYYY-MM
  final int opening;
  final int moneyIn;
  final int moneyOut;
  final int closing;
  final List<StatementLine> lines;
  final bool truncated;
}

/// A file the server sent: a statement's PDF.
class DownloadedFile {
  const DownloadedFile({required this.bytes, required this.filename, required this.contentType});

  final List<int> bytes;
  final String filename;
  final String contentType;
}

// Loans.

/// A date the server sends as YYYY-MM-DD, or as a timestamp at midnight: the
/// calendar day, without moving it to another time zone.
DateTime parseDay(String s) => DateTime.parse(s.length >= 10 ? s.substring(0, 10) : s);

/// A kind of loan the bank offers.
class LoanProduct {
  const LoanProduct({
    required this.id,
    required this.code,
    required this.name,
    required this.currency,
    required this.annualRateBps,
    required this.minAmount,
    required this.maxAmount,
    required this.minTermMonths,
    required this.maxTermMonths,
    required this.processingFeeBps,
    this.penaltyBps = 0,
    this.graceDays = 0,
  });

  factory LoanProduct.fromJson(Map<String, dynamic> json) => LoanProduct(
    id: json['id'] as String,
    code: json['code'] as String? ?? '',
    name: json['name'] as String,
    currency: json['currency'] as String? ?? 'TZS',
    annualRateBps: (json['annual_rate_bps'] as num?)?.toInt() ?? 0,
    minAmount: (json['min_amount'] as num?)?.toInt() ?? 0,
    maxAmount: (json['max_amount'] as num?)?.toInt() ?? 0,
    minTermMonths: (json['min_term_months'] as num?)?.toInt() ?? 1,
    maxTermMonths: (json['max_term_months'] as num?)?.toInt() ?? 1,
    processingFeeBps: (json['processing_fee_bps'] as num?)?.toInt() ?? 0,
    penaltyBps: (json['penalty_bps'] as num?)?.toInt() ?? 0,
    graceDays: (json['grace_days'] as num?)?.toInt() ?? 0,
  );

  final String id;
  final String code;
  final String name;
  final String currency;
  final int annualRateBps;
  final int minAmount; // minor units
  final int maxAmount;
  final int minTermMonths;
  final int maxTermMonths;
  final int processingFeeBps; // taken from the money disbursed
  final int penaltyBps; // a month, on what's overdue
  final int graceDays; // before a penalty

  bool allowsAmount(int amount) => amount >= minAmount && amount <= maxAmount;
  bool allowsTerm(int months) => months >= minTermMonths && months <= maxTermMonths;
}

/// One instalment of a quoted schedule.
class ScheduledInstalment {
  const ScheduledInstalment({
    required this.number,
    required this.dueDate,
    required this.principal,
    required this.interest,
    required this.payment,
    required this.balance,
  });

  factory ScheduledInstalment.fromJson(Map<String, dynamic> json) => ScheduledInstalment(
    number: (json['number'] as num).toInt(),
    dueDate: parseDay(json['due_date'] as String),
    principal: (json['principal'] as num?)?.toInt() ?? 0,
    interest: (json['interest'] as num?)?.toInt() ?? 0,
    payment: (json['payment'] as num?)?.toInt() ?? 0,
    balance: (json['balance'] as num?)?.toInt() ?? 0,
  );

  final int number;
  final DateTime dueDate;
  final int principal;
  final int interest;
  final int payment;
  final int balance; // principal still owed after it
}

/// What borrowing an amount over a term would cost, if disbursed today.
class LoanQuote {
  const LoanQuote({
    required this.product,
    required this.amount,
    required this.termMonths,
    required this.instalment,
    required this.totalInterest,
    required this.totalRepaid,
    required this.fee,
    required this.netDisbursed,
    required this.schedule,
  });

  factory LoanQuote.fromJson(Map<String, dynamic> json) => LoanQuote(
    product: LoanProduct.fromJson(json['product'] as Map<String, dynamic>),
    amount: (json['amount'] as num).toInt(),
    termMonths: (json['term_months'] as num).toInt(),
    instalment: (json['instalment'] as num).toInt(),
    totalInterest: (json['total_interest'] as num?)?.toInt() ?? 0,
    totalRepaid: (json['total_repaid'] as num?)?.toInt() ?? 0,
    fee: (json['fee'] as num?)?.toInt() ?? 0,
    netDisbursed: (json['net_disbursed'] as num?)?.toInt() ?? 0,
    schedule: [
      for (final e in json['schedule'] as List<dynamic>? ?? const [])
        ScheduledInstalment.fromJson(e as Map<String, dynamic>),
    ],
  );

  final LoanProduct product;
  final int amount;
  final int termMonths;
  final int instalment;
  final int totalInterest;
  final int totalRepaid;
  final int fee;
  final int netDisbursed; // what reaches the account
  final List<ScheduledInstalment> schedule;
}

/// The body of POST /v1/loans/applications.
class LoanApplicationRequest {
  const LoanApplicationRequest({
    required this.productId,
    required this.amount,
    required this.termMonths,
    required this.purpose,
    required this.monthlyIncome,
    required this.repaymentAccountId,
  });

  final String productId;
  final int amount;
  final int termMonths;
  final String purpose;
  final int monthlyIncome;
  final String repaymentAccountId;

  Map<String, dynamic> toJson() => {
    'product_id': productId,
    'amount': amount,
    'term_months': termMonths,
    'purpose': purpose,
    'monthly_income': monthlyIncome,
    'repayment_account_id': repaymentAccountId,
  };
}

/// Where an application is.
enum LoanApplicationStatus {
  submitted('submitted'),
  recommended('recommended'),
  declined('declined'),
  approved('approved'),
  rejected('rejected'),
  disbursed('disbursed'),
  cancelled('cancelled'),
  unknown('');

  const LoanApplicationStatus(this.wire);
  final String wire;

  static LoanApplicationStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);

  /// Before approval, the customer may still withdraw it.
  bool get canCancel => this == submitted || this == recommended;

  /// Still with the bank: neither decided against, withdrawn nor paid out.
  bool get isOpen => this == submitted || this == recommended || this == approved;
}

class LoanApplication {
  const LoanApplication({
    required this.id,
    required this.number,
    required this.product,
    required this.amount,
    required this.termMonths,
    required this.purpose,
    required this.monthlyIncome,
    required this.repaymentAccountId,
    required this.instalment,
    required this.status,
    this.recommendReason = '',
    this.decisionReason = '',
    this.loanId,
    required this.createdAt,
  });

  factory LoanApplication.fromJson(Map<String, dynamic> json) => LoanApplication(
    id: json['id'] as String,
    number: json['number'] as String? ?? '',
    product: LoanProduct.fromJson(json['product'] as Map<String, dynamic>),
    amount: (json['amount'] as num).toInt(),
    termMonths: (json['term_months'] as num).toInt(),
    purpose: json['purpose'] as String? ?? '',
    monthlyIncome: (json['monthly_income'] as num?)?.toInt() ?? 0,
    repaymentAccountId: json['repayment_account_id'] as String? ?? '',
    instalment: (json['instalment'] as num?)?.toInt() ?? 0,
    status: LoanApplicationStatus.parse(json['status'] as String?),
    recommendReason: json['recommend_reason'] as String? ?? '',
    decisionReason: json['decision_reason'] as String? ?? '',
    loanId: json['loan_id'] as String?,
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final String id;
  final String number; // LA0000001
  final LoanProduct product;
  final int amount;
  final int termMonths;
  final String purpose;
  final int monthlyIncome;
  final String repaymentAccountId;
  final int instalment;
  final LoanApplicationStatus status;
  final String recommendReason;
  final String decisionReason;
  final String? loanId; // once disbursed
  final DateTime createdAt;

  /// Why the bank said no: the officer's reason for a decline, the
  /// approver's for a rejection.
  String get refusalReason => switch (status) {
    LoanApplicationStatus.declined => recommendReason,
    LoanApplicationStatus.rejected => decisionReason,
    _ => '',
  };
}

/// Where an instalment is.
enum InstalmentStatus {
  due('due'),
  overdue('overdue'),
  paid('paid'),
  unknown('');

  const InstalmentStatus(this.wire);
  final String wire;

  static InstalmentStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

/// One instalment of a loan, with what has been paid of it.
class InstalmentLine {
  const InstalmentLine({
    required this.number,
    required this.dueDate,
    required this.principal,
    required this.interest,
    this.penalty = 0,
    required this.payment,
    this.paidPrincipal = 0,
    this.paidInterest = 0,
    this.paidPenalty = 0,
    required this.owed,
    required this.status,
  });

  factory InstalmentLine.fromJson(Map<String, dynamic> json) => InstalmentLine(
    number: (json['number'] as num).toInt(),
    dueDate: parseDay(json['due_date'] as String),
    principal: (json['principal'] as num?)?.toInt() ?? 0,
    interest: (json['interest'] as num?)?.toInt() ?? 0,
    penalty: (json['penalty'] as num?)?.toInt() ?? 0,
    payment: (json['payment'] as num?)?.toInt() ?? 0,
    paidPrincipal: (json['paid_principal'] as num?)?.toInt() ?? 0,
    paidInterest: (json['paid_interest'] as num?)?.toInt() ?? 0,
    paidPenalty: (json['paid_penalty'] as num?)?.toInt() ?? 0,
    owed: (json['owed'] as num?)?.toInt() ?? 0,
    status: InstalmentStatus.parse(json['status'] as String?),
  );

  final int number;
  final DateTime dueDate;
  final int principal;
  final int interest;
  final int penalty;
  final int payment; // all three
  final int paidPrincipal;
  final int paidInterest;
  final int paidPenalty;
  final int owed; // still unpaid
  final InstalmentStatus status;

  int get paid => paidPrincipal + paidInterest + paidPenalty;
}

/// Money that moved on a loan: the disbursement, interest, penalties,
/// repayments.
class LoanPosting {
  const LoanPosting({
    required this.id,
    required this.kind,
    required this.amount,
    required this.source,
    required this.status,
    this.failureReason = '',
    this.instalment,
    required this.createdAt,
  });

  factory LoanPosting.fromJson(Map<String, dynamic> json) => LoanPosting(
    id: json['id'] as String,
    kind: json['kind'] as String? ?? '',
    amount: (json['amount'] as num?)?.toInt() ?? 0,
    source: json['source'] as String? ?? '',
    status: json['status'] as String? ?? '',
    failureReason: json['failure_reason'] as String? ?? '',
    instalment: (json['instalment'] as num?)?.toInt(),
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final String id;
  final String kind; // disbursement, interest, penalty, repayment, ...
  final int amount;
  final String source; // system, auto, app or branch
  final String status; // posting, posted or failed
  final String failureReason; // a code, like insufficient_funds
  final int? instalment;
  final DateTime createdAt;
}

/// Where a loan is.
enum LoanStatus {
  disbursing('disbursing'),
  active('active'),
  closed('closed'),
  writtenOff('written_off'),
  failed('failed'),
  unknown('');

  const LoanStatus(this.wire);
  final String wire;

  static LoanStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

class Loan {
  const Loan({
    required this.id,
    required this.number,
    required this.product,
    required this.principal,
    required this.fee,
    required this.annualRateBps,
    required this.termMonths,
    required this.instalment,
    required this.repaymentAccountId,
    required this.status,
    this.daysInArrears = 0,
    this.classification = 'current',
    required this.outstanding,
    required this.principalOutstanding,
    this.overdue = 0,
    this.nextDue,
    this.schedule = const [],
    this.postings = const [],
    this.disbursedAt,
    this.closedAt,
  });

  factory Loan.fromJson(Map<String, dynamic> json) => Loan(
    id: json['id'] as String,
    number: json['number'] as String? ?? '',
    product: LoanProduct.fromJson(json['product'] as Map<String, dynamic>),
    principal: (json['principal'] as num).toInt(),
    fee: (json['fee'] as num?)?.toInt() ?? 0,
    annualRateBps: (json['annual_rate_bps'] as num?)?.toInt() ?? 0,
    termMonths: (json['term_months'] as num?)?.toInt() ?? 0,
    instalment: (json['instalment'] as num?)?.toInt() ?? 0,
    repaymentAccountId: json['repayment_account_id'] as String? ?? '',
    status: LoanStatus.parse(json['status'] as String?),
    daysInArrears: (json['days_in_arrears'] as num?)?.toInt() ?? 0,
    classification: json['classification'] as String? ?? 'current',
    outstanding: (json['outstanding'] as num?)?.toInt() ?? 0,
    principalOutstanding: (json['principal_outstanding'] as num?)?.toInt() ?? 0,
    overdue: (json['overdue'] as num?)?.toInt() ?? 0,
    nextDue: json['next_due'] == null ? null : InstalmentLine.fromJson(json['next_due'] as Map<String, dynamic>),
    schedule: [
      for (final e in json['schedule'] as List<dynamic>? ?? const [])
        InstalmentLine.fromJson(e as Map<String, dynamic>),
    ],
    postings: [
      for (final e in json['postings'] as List<dynamic>? ?? const []) LoanPosting.fromJson(e as Map<String, dynamic>),
    ],
    disbursedAt: json['disbursed_at'] == null ? null : DateTime.parse(json['disbursed_at'] as String),
    closedAt: json['closed_at'] == null ? null : DateTime.parse(json['closed_at'] as String),
  );

  final String id;
  final String number; // LN0000001
  final LoanProduct product;
  final int principal;
  final int fee;
  final int annualRateBps;
  final int termMonths;
  final int instalment;
  final String repaymentAccountId;
  final LoanStatus status;
  final int daysInArrears;
  final String classification; // current, especially_mentioned, substandard, doubtful, loss
  final int outstanding; // what the ledger says is owed now
  final int principalOutstanding;
  final int overdue; // charged and unpaid
  final InstalmentLine? nextDue;
  final List<InstalmentLine> schedule; // only on GET /v1/loans/{id}
  final List<LoanPosting> postings; // likewise
  final DateTime? disbursedAt;
  final DateTime? closedAt;

  String get currency => product.currency;
  bool get inArrears => daysInArrears > 0 || overdue > 0;

  /// The customer's repayments, newest first.
  List<LoanPosting> get repayments => [
    for (final p in postings.reversed)
      if (p.kind == 'repayment') p,
  ];
}

/// A customer's applications and loans.
class MyLoans {
  const MyLoans({required this.applications, required this.loans});

  factory MyLoans.fromJson(Map<String, dynamic> json) => MyLoans(
    applications: [
      for (final e in json['applications'] as List<dynamic>? ?? const [])
        LoanApplication.fromJson(e as Map<String, dynamic>),
    ],
    loans: [
      for (final e in json['loans'] as List<dynamic>? ?? const [])
        if (LoanStatus.parse((e as Map<String, dynamic>)['status'] as String?) != LoanStatus.failed) Loan.fromJson(e),
    ],
  );

  final List<LoanApplication> applications;
  final List<Loan> loans;
}

/// What clears a loan today.
class LoanPayoff {
  const LoanPayoff({
    required this.overdue,
    required this.principalOutstanding,
    required this.accruedInterest,
    required this.amount,
    required this.asOf,
  });

  factory LoanPayoff.fromJson(Map<String, dynamic> json) => LoanPayoff(
    overdue: (json['overdue'] as num?)?.toInt() ?? 0,
    principalOutstanding: (json['principal_outstanding'] as num?)?.toInt() ?? 0,
    accruedInterest: (json['accrued_interest'] as num?)?.toInt() ?? 0,
    amount: (json['amount'] as num).toInt(),
    asOf: parseDay(json['as_of'] as String),
  );

  final int overdue; // charged and unpaid: penalties, interest, principal
  final int principalOutstanding; // not yet due
  final int accruedInterest; // since the last due date
  final int amount; // all of it
  final DateTime asOf;
}

/// A repayment's status.
enum RepaymentStatus {
  posting('posting'),
  posted('posted'),
  failed('failed'),
  unknown('');

  const RepaymentStatus(this.wire);
  final String wire;

  static RepaymentStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

/// A payment toward a loan, as POST /v1/loans/{id}/repayments answers.
class Repayment {
  const Repayment({
    required this.id,
    required this.amount,
    required this.status,
    this.failureReason = '',
    this.prepaid = 0,
  });

  factory Repayment.fromJson(Map<String, dynamic> json) => Repayment(
    id: json['id'] as String,
    amount: (json['amount'] as num).toInt(),
    status: RepaymentStatus.parse(json['status'] as String?),
    failureReason: json['failure_reason'] as String? ?? '',
    prepaid: ((json['allocation'] as Map<String, dynamic>?)?['prepay'] as num?)?.toInt() ?? 0,
  );

  final String id;
  final int amount;
  final RepaymentStatus status;

  /// The ledger's refusal, as a code: insufficient_funds, min_balance.
  final String failureReason;

  /// Beyond what was due: it lowers the instalments to come.
  final int prepaid;
}

/// Why the customer is checking their phone.
enum PhonePurpose {
  trustPhone('trust_phone'),
  resetPin('reset_pin');

  const PhonePurpose(this.wire);
  final String wire;
}

/// A code on its way to the customer's phone.
class PhoneChallenge {
  const PhoneChallenge({required this.id, required this.maskedPhone, required this.expiresAt, required this.resendAt});

  factory PhoneChallenge.fromJson(Map<String, dynamic> json) => PhoneChallenge(
    id: json['challenge_id'] as String,
    maskedPhone: json['masked_phone'] as String,
    expiresAt: DateTime.parse(json['expires_at'] as String),
    resendAt: DateTime.parse(json['resend_at'] as String),
  );

  final String id;

  /// Like "+255 754 ••• 456".
  final String maskedPhone;
  final DateTime expiresAt, resendAt;
}

/// One of the customer's trusted phones, from GET /v1/auth/devices.
class TrustedPhone {
  const TrustedPhone({
    required this.id,
    required this.name,
    required this.createdAt,
    required this.lastUsedAt,
    this.biometric = false,
  });

  factory TrustedPhone.fromJson(Map<String, dynamic> json) => TrustedPhone(
    id: json['id'] as String,
    name: json['name'] as String? ?? '',
    createdAt: DateTime.parse(json['created_at'] as String),
    lastUsedAt: DateTime.parse(json['last_used_at'] as String),
    biometric: json['biometric'] as bool? ?? false,
  );

  final String id;
  final String name;
  final DateTime createdAt, lastUsedAt;

  /// Fingerprint sign-in is on, on that phone.
  final bool biometric;
}

/// What a notification is about: the inbox's filters.
enum NoticeKind {
  money('money'),
  loans('loans'),
  security('security'),
  support('support');

  const NoticeKind(this.wire);
  final String wire;

  static NoticeKind parse(String? s) =>
      NoticeKind.values.firstWhere((k) => k.wire == s, orElse: () => NoticeKind.money);
}

/// A note in the inbox behind the bell, in English and Swahili.
class Notice {
  const Notice({
    required this.id,
    required this.kind,
    required this.title,
    required this.body,
    required this.titleSw,
    required this.bodySw,
    required this.at,
    this.link = '',
    this.readAt,
  });

  factory Notice.fromJson(Map<String, dynamic> json) => Notice(
    id: json['id'] as String,
    kind: NoticeKind.parse(json['kind'] as String?),
    title: json['title'] as String? ?? '',
    body: json['body'] as String? ?? '',
    titleSw: json['title_sw'] as String? ?? '',
    bodySw: json['body_sw'] as String? ?? '',
    link: json['link'] as String? ?? '',
    at: DateTime.parse(json['at'] as String),
    readAt: json['read_at'] == null ? null : DateTime.parse(json['read_at'] as String),
  );

  final String id;
  final NoticeKind kind;
  final String title, body, titleSw, bodySw;

  /// Where tapping it goes: `loan:ID`, `account:ID`, or nowhere.
  final String link;
  final DateTime at;
  final DateTime? readAt;

  bool get unread => readAt == null;

  /// The title in the app's language; English if a Swahili one is missing.
  String titleIn(String language) => language == 'sw' && titleSw.isNotEmpty ? titleSw : title;
  String bodyIn(String language) => language == 'sw' && bodySw.isNotEmpty ? bodySw : body;
}

/// A page of the inbox, newest first.
class NoticePage {
  const NoticePage({required this.notices, this.nextCursor});

  factory NoticePage.fromJson(Map<String, dynamic> json) => NoticePage(
    notices: [
      for (final e in (json['notifications'] as List<dynamic>? ?? const [])) Notice.fromJson(e as Map<String, dynamic>),
    ],
    nextCursor: json['next_cursor'] as String?,
  );

  final List<Notice> notices;
  final String? nextCursor;
}

/// A bank or a phone wallet on TIPS.
class Institution {
  const Institution({required this.code, required this.kind, required this.name});

  factory Institution.fromJson(Map<String, dynamic> json) =>
      Institution(code: json['code'] as String, kind: json['kind'] as String? ?? 'bank', name: json['name'] as String);

  final String code;
  final String kind; // bank or wallet
  final String name;

  bool get isWallet => kind == 'wallet';
}

/// Who an account at another bank or wallet belongs to: TIPS's name check.
class TipsPayee {
  const TipsPayee({
    required this.institution,
    required this.institutionName,
    required this.account,
    required this.name,
  });

  factory TipsPayee.fromJson(Map<String, dynamic> json) => TipsPayee(
    institution: json['institution'] as String,
    institutionName: json['institution_name'] as String? ?? '',
    account: json['account'] as String,
    name: json['name'] as String,
  );

  final String institution;
  final String institutionName;
  final String account; // a phone as 255…
  final String name;
}

/// A government bill on GePG, by its control number.
class GepgBill {
  const GepgBill({
    required this.controlNumber,
    required this.institution,
    required this.description,
    required this.payer,
    required this.amount,
    required this.due,
    required this.currency,
    required this.exact,
    required this.payBy,
    required this.status,
  });

  factory GepgBill.fromJson(Map<String, dynamic> json) => GepgBill(
    controlNumber: json['control_number'] as String,
    institution: json['institution'] as String? ?? '',
    description: json['description'] as String? ?? '',
    payer: json['payer'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    due: (json['due'] as num?)?.toInt() ?? 0,
    currency: json['currency'] as String? ?? 'TZS',
    exact: json['pay_type'] != 'partial',
    payBy: DateTime.parse(json['pay_by'] as String),
    status: json['status'] as String? ?? 'open',
  );

  final String controlNumber;
  final String institution;
  final String description;
  final String payer;
  final int amount; // minor units
  final int due; // what it still asks for
  final String currency;
  final bool exact; // only its amount due; otherwise parts may be paid
  final DateTime payBy;
  final String status; // open, paid or expired

  bool get open => status == 'open';
}

/// A company customers pay by reference: power, water, TV, airtime.
class Biller {
  const Biller({
    required this.code,
    required this.category,
    required this.name,
    required this.refLabel,
    required this.refLabelSw,
    required this.refPattern,
    required this.minAmount,
    required this.maxAmount,
    this.givesToken = false,
  });

  factory Biller.fromJson(Map<String, dynamic> json) => Biller(
    code: json['code'] as String,
    category: json['category'] as String? ?? '',
    name: json['name'] as String,
    refLabel: json['ref_label'] as String? ?? '',
    refLabelSw: json['ref_label_sw'] as String? ?? '',
    refPattern: json['ref_pattern'] as String? ?? '',
    minAmount: (json['min_amount'] as num?)?.toInt() ?? 0,
    maxAmount: (json['max_amount'] as num?)?.toInt() ?? 0,
    givesToken: json['gives_token'] as bool? ?? false,
  );

  final String code;
  final String category; // electricity, water, tv, airtime, school, insurance, merchant
  final String name;
  final String refLabel, refLabelSw; // Meter number; Namba ya mita
  final String refPattern;
  final int minAmount, maxAmount;
  final bool givesToken; // LUKU: a token for the meter

  String refLabelIn(String language) => language == 'sw' && refLabelSw.isNotEmpty ? refLabelSw : refLabel;
}

/// Who a reference belongs to, at a biller.
class BillPayee {
  const BillPayee({required this.biller, required this.reference, required this.name});

  factory BillPayee.fromJson(Map<String, dynamic> json) =>
      BillPayee(biller: json['biller'] as String, reference: json['reference'] as String, name: json['name'] as String);

  final String biller;
  final String reference;
  final String name;
}

enum PaymentKind {
  tips('tips'),
  gepg('gepg'),
  biller('biller');

  const PaymentKind(this.wire);
  final String wire;

  static PaymentKind parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => biller);
}

enum PaymentStatus {
  posting('posting'),
  sending('sending'),
  sent('sent'),
  refunding('refunding'),
  refunded('refunded'),
  failed('failed'),
  unknown('');

  const PaymentStatus(this.wire);
  final String wire;

  static PaymentStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);

  /// Still on its way: out, back, or not yet answered.
  bool get pending => this == posting || this == sending || this == refunding;
}

/// A payment out of the bank: over TIPS, or a bill.
class Payment {
  const Payment({
    required this.id,
    required this.kind,
    required this.fromAccountId,
    this.fromAccountNumber = '',
    required this.amount,
    required this.fee,
    required this.currency,
    required this.target,
    required this.targetName,
    this.reference = '',
    this.payeeName = '',
    this.description = '',
    required this.status,
    this.receipt = '',
    this.token = '',
    this.failureReason = '',
    required this.createdAt,
  });

  factory Payment.fromJson(Map<String, dynamic> json) => Payment(
    id: json['id'] as String,
    kind: PaymentKind.parse(json['kind'] as String?),
    fromAccountId: json['from_account_id'] as String? ?? '',
    fromAccountNumber: json['from_account_number'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    fee: (json['fee'] as num?)?.toInt() ?? 0,
    currency: json['currency'] as String,
    target: json['target'] as String? ?? '',
    targetName: json['target_name'] as String? ?? '',
    reference: json['reference'] as String? ?? '',
    payeeName: json['payee_name'] as String? ?? '',
    description: json['description'] as String? ?? '',
    status: PaymentStatus.parse(json['status'] as String?),
    receipt: json['receipt'] as String? ?? '',
    token: json['token'] as String? ?? '',
    failureReason: json['failure_reason'] as String? ?? '',
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final String id;
  final PaymentKind kind;
  final String fromAccountId;
  final String fromAccountNumber;
  final int amount, fee; // minor units
  final String currency;
  final String target; // institution code, control number, or biller code
  final String targetName; // M-Pesa; TRA; TANESCO LUKU
  final String reference; // the account, phone, or meter
  final String payeeName;
  final String description;
  final PaymentStatus status;
  final String receipt;
  final String token; // LUKU's, for the meter
  final String failureReason;
  final DateTime createdAt;

  int get total => amount + fee;

  /// Who was paid, in a line: Neema Lyimo, or TANESCO LUKU.
  String get payee => kind == PaymentKind.tips && payeeName.isNotEmpty ? payeeName : targetName;
}

/// A page of payments, newest first. [nextCursor] is null on the last page.
class PaymentPage {
  const PaymentPage({required this.payments, this.nextCursor});

  factory PaymentPage.fromJson(Map<String, dynamic> json) => PaymentPage(
    payments: [
      for (final p in json['payments'] as List<dynamic>? ?? const []) Payment.fromJson(p as Map<String, dynamic>),
    ],
    nextCursor: json['next_cursor'] as String?,
  );

  final List<Payment> payments;
  final String? nextCursor;
}

/// The ways money leaves an account, each with its own daily limit.
enum LimitChannel {
  transfer('transfer'),
  tips('tips'),
  bill('bill'),
  cash('cash'),
  card('card');

  const LimitChannel(this.wire);
  final String wire;

  static LimitChannel? parse(String? s) => values.where((v) => v.wire == s).firstOrNull;
}

/// One channel's daily limit on an account.
class DailyLimit {
  const DailyLimit({
    required this.channel,
    required this.limit,
    required this.max,
    required this.used,
    this.own = false,
  });

  factory DailyLimit.fromJson(Map<String, dynamic> json) => DailyLimit(
    channel: LimitChannel.parse(json['channel'] as String?) ?? LimitChannel.transfer,
    limit: (json['limit'] as num).toInt(),
    max: (json['max'] as num).toInt(),
    used: (json['used'] as num?)?.toInt() ?? 0,
    own: json['own'] as bool? ?? false,
  );

  final LimitChannel channel;
  final int limit, max, used; // minor units
  final bool own; // the customer set it
}

/// Where a cash code is used.
enum CashPlace {
  agent('agent'),
  atm('atm');

  const CashPlace(this.wire);
  final String wire;

  static CashPlace parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => agent);
}

enum WithdrawalStatus {
  holding('holding'),
  open('open'),
  paying('paying'),
  used('used'),
  cancelling('cancelling'),
  cancelled('cancelled'),
  expiring('expiring'),
  expired('expired'),
  failed('failed'),
  unknown('');

  const WithdrawalStatus(this.wire);
  final String wire;

  static WithdrawalStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

/// A cash code, for taking money out at an agent or ATM without a card. The
/// code itself comes once, in the answer that made it.
class Withdrawal {
  const Withdrawal({
    required this.id,
    required this.accountId,
    required this.place,
    required this.amount,
    required this.fee,
    required this.currency,
    required this.status,
    this.code = '',
    required this.expiresAt,
    this.usedBy = '',
    this.reason = '',
    required this.createdAt,
  });

  factory Withdrawal.fromJson(Map<String, dynamic> json) => Withdrawal(
    id: json['id'] as String,
    accountId: json['account_id'] as String? ?? '',
    place: CashPlace.parse(json['place'] as String?),
    amount: (json['amount'] as num).toInt(),
    fee: (json['fee'] as num?)?.toInt() ?? 0,
    currency: json['currency'] as String? ?? 'TZS',
    status: WithdrawalStatus.parse(json['status'] as String?),
    code: json['code'] as String? ?? '',
    expiresAt: DateTime.parse(json['expires_at'] as String),
    usedBy: json['used_by'] as String? ?? '',
    reason: json['reason'] as String? ?? '',
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final String id;
  final String accountId;
  final CashPlace place;
  final int amount, fee; // minor units
  final String currency;
  final WithdrawalStatus status;
  final String code;
  final DateTime expiresAt;
  final String usedBy; // the agent or ATM that paid it
  final String reason;
  final DateTime createdAt;

  /// Waiting for an agent: the money is held.
  bool get waiting => status == WithdrawalStatus.open || status == WithdrawalStatus.holding;
}

/// A place that pays cash codes out.
class CashAgent {
  const CashAgent({
    required this.id,
    required this.isAtm,
    required this.name,
    required this.area,
    required this.region,
  });

  factory CashAgent.fromJson(Map<String, dynamic> json) => CashAgent(
    id: json['id'] as String,
    isAtm: json['kind'] == 'atm',
    name: json['name'] as String,
    area: json['area'] as String? ?? '',
    region: json['region'] as String? ?? '',
  );

  final String id;
  final bool isAtm;
  final String name, area, region;
}

enum OrderKind {
  transfer('transfer'),
  tips('tips'),
  biller('biller');

  const OrderKind(this.wire);
  final String wire;

  static OrderKind parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => transfer);
}

enum OrderStatus {
  active('active'),
  paused('paused'),
  ended('ended'),
  cancelled('cancelled');

  const OrderStatus(this.wire);
  final String wire;

  static OrderStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => ended);

  bool get live => this == active || this == paused;
}

DateTime _date(String s) => DateTime.parse(s); // 2026-12-25: midnight, local

String _wireDate(DateTime d) =>
    '${d.year.toString().padLeft(4, '0')}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';

/// A standing order: the same payment, weekly or monthly.
class StandingOrder {
  const StandingOrder({
    required this.id,
    required this.fromAccountId,
    this.fromAccountNumber = '',
    required this.kind,
    required this.target,
    this.targetName = '',
    this.reference = '',
    required this.payeeName,
    required this.amount,
    required this.currency,
    this.note = '',
    required this.monthly,
    required this.day,
    required this.startDate,
    this.endDate,
    required this.nextRun,
    required this.status,
    this.failures = 0,
    this.lastResult = '',
    this.runs = const [],
  });

  factory StandingOrder.fromJson(Map<String, dynamic> json) => StandingOrder(
    id: json['id'] as String,
    fromAccountId: json['from_account_id'] as String? ?? '',
    fromAccountNumber: json['from_account_number'] as String? ?? '',
    kind: OrderKind.parse(json['kind'] as String?),
    target: json['target'] as String? ?? '',
    targetName: json['target_name'] as String? ?? '',
    reference: json['reference'] as String? ?? '',
    payeeName: json['payee_name'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    currency: json['currency'] as String? ?? 'TZS',
    note: json['note'] as String? ?? '',
    monthly: json['frequency'] == 'monthly',
    day: (json['day'] as num?)?.toInt() ?? 1,
    startDate: _date(json['start_date'] as String),
    endDate: json['end_date'] == null ? null : _date(json['end_date'] as String),
    nextRun: _date(json['next_run'] as String),
    status: OrderStatus.parse(json['status'] as String?),
    failures: (json['failures'] as num?)?.toInt() ?? 0,
    lastResult: json['last_result'] as String? ?? '',
    runs: [for (final r in json['runs'] as List<dynamic>? ?? const []) OrderRun.fromJson(r as Map<String, dynamic>)],
  );

  final String id;
  final String fromAccountId;
  final String fromAccountNumber;
  final OrderKind kind;
  final String target; // an account number, an institution, a biller
  final String targetName; // M-Pesa; TANESCO LUKU
  final String reference; // the phone, account or meter, outside BOT
  final String payeeName;
  final int amount;
  final String currency;
  final String note;
  final bool monthly; // or weekly
  final int day; // weekly: 1 Monday to 7 Sunday; monthly: 1 to 28
  final DateTime startDate;
  final DateTime? endDate;
  final DateTime nextRun;
  final OrderStatus status;
  final int failures;
  final String lastResult;
  final List<OrderRun> runs;
}

/// One date a standing order was due.
class OrderRun {
  const OrderRun({required this.date, required this.result, this.reason = '', this.transferId, this.paymentId});

  factory OrderRun.fromJson(Map<String, dynamic> json) => OrderRun(
    date: _date(json['date'] as String),
    result: json['result'] as String? ?? '',
    reason: json['reason'] as String? ?? '',
    transferId: json['transfer_id'] as String?,
    paymentId: json['payment_id'] as String?,
  );

  final DateTime date;
  final String result; // paid, held or failed
  final String reason;
  final String? transferId;
  final String? paymentId;
}

/// A new standing order, as the app asks for it.
class NewStandingOrder {
  const NewStandingOrder({
    required this.fromAccountId,
    required this.kind,
    this.toAccountNumber,
    this.institution,
    this.account,
    this.biller,
    this.reference,
    required this.amount,
    this.note = '',
    required this.monthly,
    required this.day,
    required this.startDate,
    this.endDate,
  });

  final String fromAccountId;
  final OrderKind kind;
  final String? toAccountNumber, institution, account, biller, reference;
  final int amount;
  final String note;
  final bool monthly;
  final int day;
  final DateTime startDate;
  final DateTime? endDate;

  Map<String, dynamic> toJson() => {
    'from_account_id': fromAccountId,
    'kind': kind.wire,
    'to_account_number': ?toAccountNumber,
    'institution': ?institution,
    'account': ?account,
    'biller': ?biller,
    'reference': ?reference,
    'amount': amount,
    if (note.isNotEmpty) 'note': note,
    'frequency': monthly ? 'monthly' : 'weekly',
    'day': day,
    'start_date': _wireDate(startDate),
    if (endDate != null) 'end_date': _wireDate(endDate!),
  };
}

enum RequestStatus {
  pending,
  paying,
  paid,
  declined,
  cancelled,
  expired;

  static RequestStatus parse(String s) => values.firstWhere((v) => v.name == s, orElse: () => expired);
}

/// Money asked for, by the customer or of them.
class MoneyRequest {
  const MoneyRequest({
    required this.id,
    required this.incoming,
    required this.status,
    required this.amount,
    required this.currency,
    this.note = '',
    required this.name,
    required this.toAccountNumber,
    this.accountId,
    this.transferId,
    required this.expiresAt,
    required this.createdAt,
  });

  factory MoneyRequest.fromJson(Map<String, dynamic> json) => MoneyRequest(
    id: json['id'] as String,
    incoming: json['direction'] == 'incoming',
    status: RequestStatus.parse(json['status'] as String),
    amount: json['amount'] as int,
    currency: json['currency'] as String,
    note: json['note'] as String? ?? '',
    name: json['name'] as String? ?? '',
    toAccountNumber: json['to_account_number'] as String,
    accountId: json['account_id'] as String?,
    transferId: json['transfer_id'] as String?,
    expiresAt: DateTime.parse(json['expires_at'] as String),
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final String id;

  /// Asked of the customer; otherwise they asked.
  final bool incoming;
  final RequestStatus status;
  final int amount;
  final String currency;
  final String note;

  /// The other side, masked: Grace M.
  final String name;

  /// Where it is paid into: the requester's account.
  final String toAccountNumber;
  final String? accountId;
  final String? transferId;
  final DateTime expiresAt;
  final DateTime createdAt;

  MoneyRequest withStatus(RequestStatus s, {String? transferId}) => MoneyRequest(
    id: id,
    incoming: incoming,
    status: s,
    amount: amount,
    currency: currency,
    note: note,
    name: name,
    toAccountNumber: toAccountNumber,
    accountId: accountId,
    transferId: transferId ?? this.transferId,
    expiresAt: expiresAt,
    createdAt: createdAt,
  );
}

enum CardKind {
  virtual('virtual'),
  physical('physical');

  const CardKind(this.wire);
  final String wire;

  static CardKind parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => virtual);
}

enum CardStatus {
  ordered('ordered'),
  ready('ready'),
  active('active'),
  cancelled('cancelled'),
  expired('expired'),
  unknown('');

  const CardStatus(this.wire);
  final String wire;

  static CardStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

/// A debit card. The app never keeps its number: [CardDetails] shows it
/// for a moment, after the PIN or fingerprint.
class BankCard {
  const BankCard({
    required this.id,
    required this.accountId,
    this.accountNumber = '',
    required this.kind,
    required this.last4,
    required this.expMonth,
    required this.expYear,
    this.name = '',
    required this.status,
    this.frozen = false,
    this.online = true,
    this.contactless = true,
    this.abroad = false,
    this.pinSet = false,
    this.pinBlocked = false,
    this.branch = '',
    this.readyOn,
    this.fee = 0,
  });

  factory BankCard.fromJson(Map<String, dynamic> json) => BankCard(
    id: json['id'] as String,
    accountId: json['account_id'] as String? ?? '',
    accountNumber: json['account_number'] as String? ?? '',
    kind: CardKind.parse(json['kind'] as String?),
    last4: json['last4'] as String? ?? '',
    expMonth: (json['exp_month'] as num?)?.toInt() ?? 1,
    expYear: (json['exp_year'] as num?)?.toInt() ?? 2000,
    name: json['name'] as String? ?? '',
    status: CardStatus.parse(json['status'] as String?),
    frozen: json['frozen'] as bool? ?? false,
    online: json['online'] as bool? ?? true,
    contactless: json['contactless'] as bool? ?? true,
    abroad: json['abroad'] as bool? ?? false,
    pinSet: json['pin_set'] as bool? ?? false,
    pinBlocked: json['pin_blocked'] as bool? ?? false,
    branch: json['branch'] as String? ?? '',
    readyOn: json['ready_on'] == null ? null : DateTime.tryParse(json['ready_on'] as String),
    fee: (json['fee'] as num?)?.toInt() ?? 0,
  );

  final String id, accountId, accountNumber;
  final CardKind kind;
  final String last4;
  final int expMonth, expYear;
  final String name; // as printed: BARAKA M.
  final CardStatus status;
  final bool frozen, online, contactless, abroad;
  final bool pinSet, pinBlocked;
  final String branch; // physical: where to collect it
  final DateTime? readyOn; // physical: when it reaches the branch
  final int fee;

  bool get live => status != CardStatus.cancelled && status != CardStatus.expired;
  bool get physical => kind == CardKind.physical;

  /// 11/29.
  String get expiry => '${expMonth.toString().padLeft(2, '0')}/${(expYear % 100).toString().padLeft(2, '0')}';

  BankCard copyWith({bool? frozen, bool? online, bool? contactless, bool? abroad}) => BankCard(
    id: id,
    accountId: accountId,
    accountNumber: accountNumber,
    kind: kind,
    last4: last4,
    expMonth: expMonth,
    expYear: expYear,
    name: name,
    status: status,
    frozen: frozen ?? this.frozen,
    online: online ?? this.online,
    contactless: contactless ?? this.contactless,
    abroad: abroad ?? this.abroad,
    pinSet: pinSet,
    pinBlocked: pinBlocked,
    branch: branch,
    readyOn: readyOn,
    fee: fee,
  );
}

/// A card's number, expiry and security code: shown, never kept.
class CardDetails {
  const CardDetails({
    required this.pan,
    required this.expMonth,
    required this.expYear,
    required this.cvv,
    this.name = '',
  });

  factory CardDetails.fromJson(Map<String, dynamic> json) => CardDetails(
    pan: json['pan'] as String,
    expMonth: (json['exp_month'] as num).toInt(),
    expYear: (json['exp_year'] as num).toInt(),
    cvv: json['cvv'] as String,
    name: json['name'] as String? ?? '',
  );

  final String pan;
  final int expMonth, expYear;
  final String cvv, name;

  /// 9834 0123 4567 8901.
  String get grouped =>
      [for (var i = 0; i < pan.length; i += 4) pan.substring(i, (i + 4).clamp(0, pan.length))].join(' ');
}

enum CardPaymentStatus {
  holding('holding'),
  held('held'),
  settling('settling'),
  settled('settled'),
  releasing('releasing'),
  released('released'),
  refunding('refunding'),
  refunded('refunded'),
  declined('declined'),
  unknown('');

  const CardPaymentStatus(this.wire);
  final String wire;

  static CardPaymentStatus parse(String? s) => values.firstWhere((v) => v.wire == s, orElse: () => unknown);
}

/// A payment on a card: at a shop, online, at an ATM, or a shop's refund.
class CardPayment {
  const CardPayment({
    required this.id,
    this.refund = false,
    required this.merchant,
    this.country = 'TZ',
    this.entry = 'online',
    required this.amount,
    this.currency = 'TZS',
    this.shopAmount = 0,
    this.shopCurrency = 'TZS',
    this.captured = 0,
    this.refunded = 0,
    required this.status,
    this.reason = '',
    required this.createdAt,
  });

  factory CardPayment.fromJson(Map<String, dynamic> json) => CardPayment(
    id: json['id'] as String,
    refund: json['kind'] == 'refund',
    merchant: json['merchant'] as String? ?? '',
    country: json['country'] as String? ?? 'TZ',
    entry: json['entry'] as String? ?? 'online',
    amount: (json['amount'] as num?)?.toInt() ?? 0,
    currency: json['currency'] as String? ?? 'TZS',
    shopAmount: (json['shop_amount'] as num?)?.toInt() ?? 0,
    shopCurrency: json['shop_currency'] as String? ?? 'TZS',
    captured: (json['captured'] as num?)?.toInt() ?? 0,
    refunded: (json['refunded'] as num?)?.toInt() ?? 0,
    status: CardPaymentStatus.parse(json['status'] as String?),
    reason: json['reason'] as String? ?? '',
    createdAt: DateTime.parse(json['created_at'] as String),
  );

  final String id;
  final bool refund;
  final String merchant, country, entry;
  final int amount; // in the account's currency, any fx fee in it
  final String currency;
  final int shopAmount;
  final String shopCurrency;
  final int captured, refunded;
  final CardPaymentStatus status;
  final String reason; // a decline's
  final DateTime createdAt;

  bool get pending => status == CardPaymentStatus.held || status == CardPaymentStatus.holding;
  bool get declined => status == CardPaymentStatus.declined;
  bool get released => status == CardPaymentStatus.released || status == CardPaymentStatus.releasing;

  /// What it cost in the end: what the shop took once settled, else what's held.
  int get shown => status == CardPaymentStatus.settled ? captured : amount;
}

/// A card, with what it spent today and its recent payments.
class CardView {
  const CardView({required this.card, this.spentToday = 0, this.dailyLimit = 0, this.activity = const []});

  factory CardView.fromJson(Map<String, dynamic> json) => CardView(
    card: BankCard.fromJson(json),
    spentToday: (json['spent_today'] as num?)?.toInt() ?? 0,
    dailyLimit: (json['daily_limit'] as num?)?.toInt() ?? 0,
    activity: [
      for (final p in (json['activity'] as List<dynamic>? ?? [])) CardPayment.fromJson(p as Map<String, dynamic>),
    ],
  );

  final BankCard card;
  final int spentToday, dailyLimit;
  final List<CardPayment> activity;
}

// The support chat: BOT Assistant, and a person when it can't help.

/// Who wrote a chat message.
enum ChatRole {
  customer('customer'),
  assistant('assistant'),
  staff('staff'),
  system('system');

  const ChatRole(this.wire);
  final String wire;

  static ChatRole parse(String? s) => ChatRole.values.firstWhere((r) => r.wire == s, orElse: () => ChatRole.system);
}

/// Something the assistant looked up and put in the chat: a loan, card,
/// payment, transaction or account. [data] is the bank's own JSON for it.
class ChatCard {
  const ChatCard({required this.kind, required this.id, this.data = const {}});

  factory ChatCard.fromJson(Map<String, dynamic> json) => ChatCard(
    kind: json['kind'] as String? ?? '',
    id: '${json['id'] ?? ''}',
    data: json['data'] as Map<String, dynamic>? ?? const {},
  );

  final String kind, id;
  final Map<String, dynamic> data;
}

/// A button the assistant suggests: it opens the app's own screen for it.
class ChatAction {
  const ChatAction({required this.kind, this.target = ''});

  factory ChatAction.fromJson(Map<String, dynamic> json) =>
      ChatAction(kind: json['kind'] as String? ?? '', target: json['target'] as String? ?? '');

  final String kind; // open_loan, pay_loan, open_card, freeze_card, open_statement, ...
  final String target; // the loan, card or account it's about, if any
}

class ChatMessage {
  const ChatMessage({
    required this.id,
    required this.role,
    required this.text,
    required this.at,
    this.cards = const [],
    this.actions = const [],
    this.staffName = '',
  });

  factory ChatMessage.fromJson(Map<String, dynamic> json) => ChatMessage(
    id: json['id'] as String? ?? '',
    role: ChatRole.parse(json['role'] as String?),
    text: json['text'] as String? ?? '',
    at: DateTime.tryParse(json['at'] as String? ?? '') ?? DateTime.now(),
    cards: [for (final c in json['cards'] as List<dynamic>? ?? const []) ChatCard.fromJson(c as Map<String, dynamic>)],
    actions: [
      for (final a in json['actions'] as List<dynamic>? ?? const []) ChatAction.fromJson(a as Map<String, dynamic>),
    ],
    staffName: json['staff_name'] as String? ?? '',
  );

  final String id;
  final ChatRole role;
  final String text;
  final DateTime at;
  final List<ChatCard> cards;
  final List<ChatAction> actions;
  final String staffName; // a person's first name, on their messages
}

/// The chat: with the assistant, or with a person while a case is open.
class Conversation {
  const Conversation({
    required this.id,
    required this.status,
    this.locale = 'en',
    this.modelReady = true,
    this.messages = const [],
    this.caseStatus,
  });

  factory Conversation.fromJson(Map<String, dynamic> json) => Conversation(
    id: json['id'] as String,
    status: json['status'] as String? ?? 'assistant',
    locale: json['locale'] as String? ?? 'en',
    modelReady: json['model'] != 'unavailable',
    messages: [
      for (final m in json['messages'] as List<dynamic>? ?? const []) ChatMessage.fromJson(m as Map<String, dynamic>),
    ],
    caseStatus: (json['case'] as Map<String, dynamic>?)?['status'] as String?,
  );

  final String id;
  final String status; // assistant, with_person or closed
  final String locale;
  final bool modelReady;
  final List<ChatMessage> messages;
  final String? caseStatus; // open or answered, while a person has the chat

  bool get withPerson => status == 'with_person';
}

/// What arrives while BOT answers a message, in order.
sealed class ChatEvent {
  const ChatEvent();
}

/// The customer's message, as the bank kept it: a PIN typed by mistake is
/// already [PIN] here.
class ChatStarted extends ChatEvent {
  const ChatStarted(this.message);
  final ChatMessage message;
}

/// What the assistant is doing: "Looking at your loans…".
class ChatStatus extends ChatEvent {
  const ChatStatus(this.text);
  final String text;
}

/// More of the answer's text.
class ChatDelta extends ChatEvent {
  const ChatDelta(this.text);
  final String text;
}

/// The answer's whole text, instead of what came so far.
class ChatReplace extends ChatEvent {
  const ChatReplace(this.text);
  final String text;
}

class ChatCardEvent extends ChatEvent {
  const ChatCardEvent(this.card);
  final ChatCard card;
}

class ChatActionEvent extends ChatEvent {
  const ChatActionEvent(this.action);
  final ChatAction action;
}

/// The answer, as kept; or the customer's message, when it went to a person.
class ChatDone extends ChatEvent {
  const ChatDone(this.message, {this.toPerson = false});
  final ChatMessage message;
  final bool toPerson;
}

/// The answer failed: model_unavailable, when the model is resting.
class ChatFailed extends ChatEvent {
  const ChatFailed(this.code);
  final String code;
}
