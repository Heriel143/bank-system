import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/util/tanqr.dart';

/// Made by rails, for merchant 123456: static, and for TSh 35,000.
const staticCode =
    '00020101021126320018tz.co.bot.merchant01061234565204581253038345802TZ5919Mama Ntilie Kitchen6013Dar es Salaam6304F4EF';

String withCrc(String body) => '$body${crc16(body).toRadixString(16).toUpperCase().padLeft(4, '0')}';

void main() {
  test('the CRC is CCITT-FALSE', () {
    expect(crc16('123456789'), 0x29B1);
  });

  test('a static BOT code: the merchant, no amount', () {
    final c = parseTanqr(staticCode)!;
    expect((c.merchant, c.name, c.amount), ('123456', 'Mama Ntilie Kitchen', null));
  });

  test('a code with an amount: in minor units', () {
    final c = parseTanqr(
      withCrc(
        '00020101021226320018tz.co.bot.merchant0106654321520458125303834540535000'
        '5802TZ5920Kariakoo Electronics6013Dar es Salaam6304',
      ),
    )!;
    expect((c.merchant, c.amount), ('654321', 3500000));
  });

  test("what isn't a BOT merchant code", () {
    expect(parseTanqr('https://example.com'), isNull);
    expect(parseTanqr(staticCode.replaceFirst('Mama', 'Baba')), isNull, reason: 'the CRC no longer matches');
    expect(
      parseTanqr(
        withCrc(
          '00020101021126310017tz.co.other.bank01061234565303834'
          '5802TZ6304',
        ),
      ),
      isNull,
      reason: "another bank's",
    );
    expect(
      parseTanqr(
        withCrc(
          '00020101021126320018tz.co.bot.merchant01061234565303840'
          '5802TZ6304',
        ),
      ),
      isNull,
      reason: 'not shillings',
    );
  });
}
