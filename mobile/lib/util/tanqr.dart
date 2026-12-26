// Merchant QR codes in the EMVCo layout Tanzania's TANQR follows: fields
// of a two-digit ID, a two-digit length and a value, ending with field 63,
// a CRC of everything before it. BOT pays only BOT merchants: field 26
// carries BOT's GUID and the merchant number.

/// What a BOT merchant QR code asks for.
class MerchantCode {
  const MerchantCode({required this.merchant, required this.name, this.amount});

  /// The merchant number, as the MERCHANT biller takes it.
  final String merchant;

  /// The shop's name, as the code prints it.
  final String name;

  /// A set amount in minor units, or null for the customer to type.
  final int? amount;
}

const tanqrGuid = 'tz.co.bot.merchant';

/// CRC-16/CCITT-FALSE, as EMVCo asks: 0x1021, from 0xFFFF.
int crc16(String data) {
  var crc = 0xFFFF;
  for (final unit in data.codeUnits) {
    crc ^= (unit & 0xFF) << 8;
    for (var i = 0; i < 8; i++) {
      crc = (crc & 0x8000) != 0 ? ((crc << 1) ^ 0x1021) & 0xFFFF : (crc << 1) & 0xFFFF;
    }
  }
  return crc;
}

/// The fields of [s], by ID, or null if they don't add up.
Map<String, String>? _fields(String s) {
  final out = <String, String>{};
  var i = 0;
  while (i < s.length) {
    if (i + 4 > s.length) return null;
    final id = s.substring(i, i + 2);
    final len = int.tryParse(s.substring(i + 2, i + 4));
    if (len == null || i + 4 + len > s.length) return null;
    out[id] = s.substring(i + 4, i + 4 + len);
    i += 4 + len;
  }
  return out;
}

/// The BOT merchant code in [raw], or null if it isn't one: another
/// scheme's, a broken CRC, or not a QR payment at all.
MerchantCode? parseTanqr(String raw) {
  final s = raw.trim();
  if (!s.startsWith('000201') || s.length < 12) return null;
  // The CRC covers everything up to and including 6304.
  final crcAt = s.length - 8;
  if (s.substring(crcAt, crcAt + 4) != '6304') return null;
  final want = int.tryParse(s.substring(s.length - 4), radix: 16);
  if (want == null || crc16(s.substring(0, s.length - 4)) != want) return null;
  final f = _fields(s);
  if (f == null) return null;
  if ((f['53'] ?? '834') != '834' || (f['58'] ?? 'TZ') != 'TZ') return null;
  final account = _fields(f['26'] ?? '');
  final merchant = account?['01'] ?? '';
  if (account?['00'] != tanqrGuid || !RegExp(r'^\d{6,8}$').hasMatch(merchant)) return null;
  int? amount;
  if (f['54'] != null) {
    final shillings = double.tryParse(f['54']!);
    if (shillings == null || shillings <= 0) return null;
    amount = (shillings * 100).round();
  }
  return MerchantCode(merchant: merchant, name: f['59'] ?? '', amount: amount);
}
