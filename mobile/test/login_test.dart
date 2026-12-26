import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/screens/login_screens.dart';
import 'package:kilele_bank/util/validation.dart';

import 'support/fake_api.dart';

const baraka = CustomerDetails(
  firstName: 'Baraka',
  lastName: 'Kweka',
  dateOfBirth: '1990-05-17',
  gender: 'male',
  phone: '+255754000102',
  nidaNumber: '19900517000000000102',
  region: 'Dar es Salaam',
  district: 'Ilala',
  street: 'Samora Avenue',
  homeBranchId: 'b1',
);

/// Baraka, active, with this phone trusted or not.
FakeBankApi bank({bool trusted = true}) => FakeBankApi()
  ..customer = const Customer(id: 'c1', customerNumber: 'KB00000042', details: baraka, status: CustomerStatus.active)
  ..device = trusted ? const TrustedDevice(id: 'd0', firstName: 'Baraka', lastName: 'Kweka') : null;

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(390, 844)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> start(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
  }

  Future<void> typePin(WidgetTester tester, String digits) async {
    for (final d in digits.split('')) {
      await tester.tap(find.byKey(Key('pin-$d')));
    }
    await tester.pump();
    await tester.pump();
  }

  Future<void> fill(WidgetTester tester, String key, String value) => tester.enterText(find.byKey(Key(key)), value);

  Future<void> checkPhone(WidgetTester tester, {String name = 'Baraka Kweka', String phone = '0754 000 102'}) async {
    await fill(tester, 'name', name);
    await fill(tester, 'account', '0010000000025');
    await fill(tester, 'phone', phone);
    await tester.tap(find.byKey(const Key('submit')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
  }

  group('PIN rules', () {
    test('four digits, no repeats, no runs', () {
      for (final ok in ['4826', '0090', '1357', '9870']) {
        expect(validatePin(ok), isNull, reason: ok);
      }
      for (final weak in ['1111', '0000', '1234', '6789', '9876', '3210']) {
        expect(validatePin(weak)?.kind, IssueKind.weakPin, reason: weak);
      }
      for (final bad in ['123', '12345', '12a4', '']) {
        expect(validatePin(bad)?.kind, IssueKind.pinFormat, reason: bad);
      }
    });
  });

  testWidgets('a trusted phone asks only for the PIN, by name', (tester) async {
    final api = bank();
    await start(tester, api);
    expect(find.text('Karibu tena, Baraka'), findsOneWidget);
    expect(find.text('Not Baraka?'), findsOneWidget);
    await typePin(tester, '4826');
    await tester.pumpAndSettle();
    expect(api.calls, contains('pinLogin'));
    expect(find.text('Hello, Baraka'), findsOneWidget);
  });

  testWidgets('a phone BOT has never trusted starts at Welcome', (tester) async {
    await start(tester, bank(trusted: false));
    expect(find.text('Create an account'), findsOneWidget);
    expect(find.text('I already bank with BOT'), findsOneWidget);
  });

  testWidgets('at start-up on a trusted phone, a surviving session ends: the PIN first', (tester) async {
    final api = bank()..signedIn = true;
    await start(tester, api);
    expect(api.calls, contains('logout'));
    expect(find.text('Karibu tena, Baraka'), findsOneWidget);
  });

  testWidgets('wrong PINs count down, and the fifth sends the customer to the phone check', (tester) async {
    final api = bank();
    await start(tester, api);
    await typePin(tester, '9999');
    await tester.pumpAndSettle();
    expect(find.text('Wrong PIN. 4 tries left.'), findsOneWidget);
    for (var i = 0; i < 3; i++) {
      await typePin(tester, '9999');
      await tester.pumpAndSettle();
    }
    expect(find.text('Wrong PIN. 1 try left before this phone needs checking again.'), findsOneWidget);
    await typePin(tester, '9999');
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('not-trusted')), findsOneWidget);
    expect(find.text("Let's check it's you"), findsOneWidget);
  });

  testWidgets('a new phone: who you are, the code, the PIN; then signed in, and trusted', (tester) async {
    final api = bank(trusted: false);
    await start(tester, api);
    await tester.tap(find.byKey(const Key('have-account')));
    await tester.pumpAndSettle();
    expect(find.text('Step 1 of 3'), findsOneWidget);

    // Wrong details: one answer for all of them, and no code.
    await checkPhone(tester, name: 'Baraka Mushi');
    expect(find.text("Those details don't match our records. Check them and try again."), findsOneWidget);
    await checkPhone(tester);
    expect(find.text('Enter the code'), findsOneWidget);
    expect(find.text('We sent 6 digits to +255 754 ••• 102. They work for 5 minutes.'), findsOneWidget);

    // Another code waits a minute.
    expect(find.text('Send a new code in 60s'), findsOneWidget);
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Send a new code in 59s'), findsOneWidget);
    await tester.pump(const Duration(seconds: 60));
    expect(find.text('Send a new code'), findsOneWidget);
    await tester.tap(find.byKey(const Key('resend')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(api.calls.where((c) => c == 'startPhone'), hasLength(3));
    expect(find.text('Send a new code in 60s'), findsOneWidget);

    await typePin(tester, '000000');
    expect(find.text("That code isn't right. 4 tries left."), findsOneWidget);
    await typePin(tester, api.lastCode);
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('Enter your PIN'), findsOneWidget);
    expect(find.text('Step 3 of 3'), findsOneWidget);

    // A wrong PIN spends the code's tries; the right one gets in.
    await typePin(tester, '9999');
    expect(find.text('Wrong PIN. 3 tries left.'), findsOneWidget);
    await typePin(tester, '4826');
    await tester.pumpAndSettle();
    expect(find.text('Hello, Baraka'), findsOneWidget);
    expect(api.device?.firstName, 'Baraka'); // for the next sign-in's greeting
  });

  testWidgets('forgot the PIN: the same checks, then a new PIN, twice', (tester) async {
    final api = bank();
    await start(tester, api);
    await tester.tap(find.byKey(const Key('forgot-pin')));
    await tester.pumpAndSettle();
    expect(find.text('Forgot your PIN?'), findsOneWidget);
    await checkPhone(tester);
    await typePin(tester, api.lastCode);
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('Choose a new PIN'), findsOneWidget);
    expect(api.purpose, PhonePurpose.resetPin);
    await typePin(tester, '5071');
    await typePin(tester, '5071');
    await tester.pumpAndSettle();
    expect(api.pin, '5071');
    expect(find.text('Hello, Baraka'), findsOneWidget);
  });

  testWidgets('"Not Baraka?" forgets this phone', (tester) async {
    final api = bank();
    await start(tester, api);
    await tester.tap(find.byKey(const Key('not-me')));
    await tester.pumpAndSettle();
    expect(api.calls, contains('forgetDevice'));
    expect(find.text('I already bank with BOT'), findsOneWidget);
  });

  testWidgets('the PIN screen in Kiswahili', (tester) async {
    await start(tester, bank());
    await tester.tap(find.byKey(const Key('lang-sw')));
    await tester.pumpAndSettle();
    expect(find.text('Weka PIN yako'), findsOneWidget);
    expect(find.text('Umesahau PIN?'), findsOneWidget);
    expect(find.text('Si Baraka?'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
