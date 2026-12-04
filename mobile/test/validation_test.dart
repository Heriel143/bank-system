import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/util/money.dart';
import 'package:kilele_bank/util/validation.dart';

void main() {
  group('email and password', () {
    test('email', () {
      expect(validateEmail('amina@example.com'), isNull);
      expect(validateEmail('  amina@example.com '), isNull);
      expect(validateEmail(''), const Issue(IssueKind.required));
      expect(validateEmail('amina'), const Issue(IssueKind.email));
      expect(validateEmail('amina@example'), const Issue(IssueKind.email));
    });

    test('a password is 12 to 128 characters, of any kind', () {
      expect(validatePassword('correct horse battery staple'), isNull);
      expect(validatePassword('x' * 12), isNull);
      expect(validatePassword('x' * 11), const Issue(IssueKind.passwordLength));
      expect(validatePassword('x' * 129), const Issue(IssueKind.passwordLength));
      // Characters, not bytes: twelve Swahili-keyboard emoji are enough.
      expect(validatePassword('🦒' * 12), isNull);
    });
  });

  group('names and addresses', () {
    test('required, and at most so long once spaces are tidied', () {
      expect(validateText('Amina', required: true), isNull);
      expect(validateText('   ', required: true), const Issue(IssueKind.required));
      expect(validateText('', required: false), isNull);
      expect(validateText('a' * 100, required: true), isNull);
      expect(validateText('a' * 101, required: true), const Issue(IssueKind.tooLong, 100));
      expect(validateText('a' * 200, required: true, max: 200), isNull);
      expect(tidy('  Sokoine    Road '), 'Sokoine Road');
    });
  });

  group('date of birth', () {
    final today = DateTime(2026, 12, 3);

    test('a date, like 1994-07-21', () {
      expect(validateDateOfBirth('1994-07-21', now: today), isNull);
      expect(validateDateOfBirth('', now: today), const Issue(IssueKind.required));
      expect(validateDateOfBirth('21/07/1994', now: today), const Issue(IssueKind.dateFormat));
      expect(validateDateOfBirth('1994-02-30', now: today), const Issue(IssueKind.dateFormat));
      expect(validateDateOfBirth('1899-12-31', now: today), const Issue(IssueKind.dateNotReal));
      expect(validateDateOfBirth('2027-01-01', now: today), const Issue(IssueKind.dateNotReal));
    });

    test('customers are at least 18', () {
      expect(validateDateOfBirth('2008-12-03', now: today), isNull, reason: '18 today');
      expect(validateDateOfBirth('2008-12-04', now: today), const Issue(IssueKind.underage));
    });
  });

  group('phone', () {
    test('Tanzanian mobile numbers, as people write them', () {
      for (final p in ['0754 123 456', '0754123456', '255754123456', '+255 754 123 456', '0654-123-456']) {
        expect(validatePhone(p), isNull, reason: p);
      }
      expect(normalizePhone('0754 123 456'), '+255754123456');
      expect(normalizePhone('255754123456'), '+255754123456');
    });

    test('not landlines, foreign numbers or short ones', () {
      expect(validatePhone(''), const Issue(IssueKind.required));
      for (final p in ['0222 123 456', '+254712345678', '075412345', '07541234567']) {
        expect(validatePhone(p), const Issue(IssueKind.phone), reason: p);
      }
    });
  });

  group('nationality and NIDA', () {
    test('nationality is two letters, Tanzania when empty', () {
      expect(validateNationality(''), isNull);
      expect(validateNationality('ke'), isNull);
      expect(normalizeNationality(' ke '), 'KE');
      expect(normalizeNationality(''), 'TZ');
      expect(validateNationality('Kenya'), const Issue(IssueKind.country));
    });

    test('a NIDA number is required for Tanzanians, and 20 digits', () {
      expect(validateNida('19940721-12345-00001-27', nationality: 'TZ'), isNull);
      expect(normalizeNida('19940721-12345-00001-27'), '19940721123450000127');
      expect(validateNida('', nationality: 'TZ'), const Issue(IssueKind.nidaRequired));
      expect(validateNida('', nationality: ''), const Issue(IssueKind.nidaRequired));
      expect(validateNida('', nationality: 'KE'), isNull);
      expect(validateNida('1234', nationality: 'KE'), const Issue(IssueKind.nida));
      expect(validateNida('1994072112345000012X', nationality: 'TZ'), const Issue(IssueKind.nida));
    });
  });

  test('gender and branch', () {
    expect(validateGender('female'), isNull);
    expect(validateGender('male'), isNull);
    expect(validateGender(null), const Issue(IssueKind.gender));
    expect(validateBranch('b1'), isNull);
    expect(validateBranch(null), const Issue(IssueKind.branch));
  });

  group('money', () {
    test('minor units, as people read them', () {
      expect(formatMoney(125000000, 'TZS'), 'TSh 1,250,000.00');
      expect(formatMoney(0, 'TZS'), 'TSh 0.00');
      expect(formatMoney(5, 'TZS'), 'TSh 0.05');
      expect(formatMoney(99999, 'TZS'), 'TSh 999.99');
      expect(formatMoney(-150, 'USD'), '-US\$ 1.50');
      expect(formatMoney(100000000000000, 'TZS'), 'TSh 1,000,000,000,000.00');
    });

    test('interest rates in basis points', () {
      expect(formatRate(350), '3.5%');
      expect(formatRate(400), '4%');
      expect(formatRate(1225), '12.25%');
    });
  });
}
