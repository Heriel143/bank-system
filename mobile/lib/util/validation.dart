// The server's rules for sign-up and the customer profile, checked here
// first so people see mistakes before they send anything. The server checks
// again, and has the last word: backend/internal/auth/service.go (Register)
// and backend/internal/core/customers.go (validate).

/// What's wrong with a value. Screens turn it into words in the customer's
/// language.
enum IssueKind {
  required,
  tooLong,
  email,
  passwordLength,
  dateFormat,
  dateNotReal,
  underage,
  gender,
  phone,
  country,
  nidaRequired,
  nida,
  branch,
  accountNumber,
  pinFormat,
  weakPin,
}

class Issue {
  const Issue(this.kind, [this.max = 0]);

  final IssueKind kind;

  /// For [IssueKind.tooLong]: the most characters allowed.
  final int max;

  @override
  bool operator ==(Object other) => other is Issue && other.kind == kind && other.max == max;

  @override
  int get hashCode => Object.hash(kind, max);

  @override
  String toString() => 'Issue($kind${max > 0 ? ', $max' : ''})';
}

const minAge = 18;

final _email = RegExp(r'^[^@\s]+@[^@\s]+\.[^@\s]+$');
final _tzMobile = RegExp(r'^\+255[67][0-9]{8}$');
final _nida = RegExp(r'^[0-9]{20}$');
final _country = RegExp(r'^[A-Z]{2}$');
final _date = RegExp(r'^\d{4}-\d{2}-\d{2}$');

/// Collapses runs of spaces, as the server does before it checks a length.
String tidy(String s) => s.trim().split(RegExp(r'\s+')).where((w) => w.isNotEmpty).join(' ');

Issue? validateEmail(String value) {
  final v = value.trim();
  if (v.isEmpty) return const Issue(IssueKind.required);
  if (v.length > 254 || !_email.hasMatch(v)) return const Issue(IssueKind.email);
  return null;
}

Issue? validatePassword(String value) {
  final n = value.runes.length;
  if (n < 12 || n > 128) return const Issue(IssueKind.passwordLength);
  return null;
}

/// A name, or another free-text field: [required], and at most [max]
/// characters once spaces are tidied.
Issue? validateText(String value, {required bool required, int max = 100}) {
  final n = tidy(value).runes.length;
  if (required && n == 0) return const Issue(IssueKind.required);
  if (n > max) return Issue(IssueKind.tooLong, max);
  return null;
}

/// A date of birth, YYYY-MM-DD, of someone at least [minAge] years old on [now].
Issue? validateDateOfBirth(String value, {DateTime? now}) {
  final v = value.trim();
  if (v.isEmpty) return const Issue(IssueKind.required);
  if (!_date.hasMatch(v)) return const Issue(IssueKind.dateFormat);
  final parts = v.split('-').map(int.parse).toList();
  final dob = DateTime.utc(parts[0], parts[1], parts[2]);
  // DateTime rolls 2001-02-30 over into March: that's not a real date.
  if (dob.month != parts[1] || dob.day != parts[2]) return const Issue(IssueKind.dateFormat);
  final today = now ?? DateTime.now();
  final todayUtc = DateTime.utc(today.year, today.month, today.day);
  if (dob.year < 1900 || dob.isAfter(todayUtc)) return const Issue(IssueKind.dateNotReal);
  final adult = DateTime.utc(dob.year + minAge, dob.month, dob.day);
  if (adult.isAfter(todayUtc)) return const Issue(IssueKind.underage);
  return null;
}

Issue? validateGender(String? value) => value == 'female' || value == 'male' ? null : const Issue(IssueKind.gender);

/// Writes a Tanzanian number the way the server stores it: 0754 123 456,
/// 255754123456 and +255 754 123 456 all become +255754123456.
String normalizePhone(String phone) {
  final p = phone.replaceAll(RegExp(r'[\s-]'), '');
  if (p.startsWith('+')) return p;
  if (p.startsWith('255')) return '+$p';
  if (p.startsWith('0')) return '+255${p.substring(1)}';
  return p;
}

Issue? validatePhone(String value) {
  if (value.trim().isEmpty) return const Issue(IssueKind.required);
  return _tzMobile.hasMatch(normalizePhone(value)) ? null : const Issue(IssueKind.phone);
}

/// A two-letter country code; empty means Tanzania.
String normalizeNationality(String value) {
  final v = value.trim().toUpperCase();
  return v.isEmpty ? 'TZ' : v;
}

Issue? validateNationality(String value) =>
    _country.hasMatch(normalizeNationality(value)) ? null : const Issue(IssueKind.country);

/// A NIDA number without its dashes and spaces.
String normalizeNida(String value) => value.replaceAll(RegExp(r'[\s-]'), '');

/// A NIDA number: required for Tanzanians, and 20 digits when given.
Issue? validateNida(String value, {required String nationality}) {
  final v = normalizeNida(value);
  if (v.isEmpty) {
    return normalizeNationality(nationality) == 'TZ' ? const Issue(IssueKind.nidaRequired) : null;
  }
  return _nida.hasMatch(v) ? null : const Issue(IssueKind.nida);
}

Issue? validateBranch(String? id) => id == null || id.isEmpty ? const Issue(IssueKind.branch) : null;

/// An account number: 13 digits, spaces allowed as people group them.
Issue? validateAccountNumber(String value) {
  final digits = value.replaceAll(' ', '');
  if (digits.isEmpty) return const Issue(IssueKind.required);
  return RegExp(r'^[0-9]{13}$').hasMatch(digits) ? null : const Issue(IssueKind.accountNumber);
}
