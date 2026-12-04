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
  );

  final String id;
  final String code;
  final String name;
  final String type; // savings or current
  final String currency;
  final int minBalance;
  final int dailyWithdrawalLimit;
  final int interestRateBps; // 1 bps = 0.01%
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
