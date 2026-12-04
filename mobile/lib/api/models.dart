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
  });

  factory Entry.fromJson(Map<String, dynamic> json) => Entry(
    id: (json['id'] as num).toInt(),
    description: json['description'] as String? ?? '',
    direction: json['direction'] as String? ?? '',
    amount: (json['amount'] as num).toInt(),
    currency: json['currency'] as String,
    at: DateTime.parse(json['at'] as String),
  );

  final int id;
  final String description;
  final String direction; // credit: money in; debit: money out
  final int amount; // minor units, always positive
  final String currency;
  final DateTime at;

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
  const TransferRequest({required this.toAccountNumber, required this.amount, this.note = ''});

  final String toAccountNumber;
  final int amount; // minor units
  final String note;

  Map<String, dynamic> toJson() => {'to_account_number': toAccountNumber, 'amount': amount, 'note': note};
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
