/// Money is an integer number of minor units. TZS and USD both have two
/// decimals, as does every currency the bank handles today.
const _decimals = {'TZS': 2, 'USD': 2};

const _symbols = {'TZS': 'TSh', 'USD': 'US\$'};

/// Formats [minor] units of [currency] for people: 125000000 TZS is
/// "TSh 1,250,000.00". Integer arithmetic only, so nothing is ever rounded.
String formatMoney(int minor, String currency) {
  final decimals = _decimals[currency] ?? 2;
  final symbol = _symbols[currency] ?? currency;
  final negative = minor < 0;
  final digits = minor.abs().toString().padLeft(decimals + 1, '0');
  final whole = digits.substring(0, digits.length - decimals);
  final fraction = digits.substring(digits.length - decimals);
  final grouped = StringBuffer();
  for (var i = 0; i < whole.length; i++) {
    if (i > 0 && (whole.length - i) % 3 == 0) grouped.write(',');
    grouped.write(whole[i]);
  }
  final amount = decimals == 0 ? '$grouped' : '$grouped.$fraction';
  return '${negative ? '-' : ''}$symbol $amount';
}

/// An interest rate in basis points, as a percentage: 350 is "3.5%".
String formatRate(int bps) {
  final whole = bps ~/ 100;
  final rest = (bps % 100).toString().padLeft(2, '0').replaceAll(RegExp(r'0+$'), '');
  return rest.isEmpty ? '$whole%' : '$whole.$rest%';
}

/// Reads an amount a customer typed, like "15,000" or "15000.5", as minor
/// units of [currency]: 1500000 and 1500050 in TZS. Null if it isn't an
/// amount, or has more decimals than the currency.
int? parseMoney(String input, String currency) {
  final decimals = _decimals[currency] ?? 2;
  final s = input.trim().replaceAll(',', '').replaceAll(' ', '');
  final m = RegExp(r'^(\d{1,15})(?:\.(\d*))?$').firstMatch(s);
  if (m == null) return null;
  final fraction = m.group(2) ?? '';
  if (fraction.length > decimals) return null;
  return int.parse(m.group(1)!) * _pow10(decimals) +
      (fraction.isEmpty ? 0 : int.parse(fraction.padRight(decimals, '0')));
}

int _pow10(int n) {
  var r = 1;
  for (var i = 0; i < n; i++) {
    r *= 10;
  }
  return r;
}
