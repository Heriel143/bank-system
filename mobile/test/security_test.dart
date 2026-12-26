import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/screens/notifications_screen.dart';

import 'money_test.dart' show aminaBank, grace;
import 'support/fake_api.dart';

/// Amina, on a phone BOT trusts: she signs in with her PIN (or finger).
FakeBankApi trustedAmina({bool fingerprint = false}) => aminaBank()
  ..device = const TrustedDevice(id: 'd1', firstName: 'Amina', lastName: 'Juma')
  ..biometric = fingerprint;

Notice note(String id, NoticeKind kind, String title, DateTime at, {bool read = false, String link = ''}) => Notice(
  id: id,
  kind: kind,
  title: title,
  body: '$title, in full',
  titleSw: '$title (sw)',
  bodySw: '',
  at: at,
  link: link,
  readAt: read ? at : null,
);

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(600, 1600)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> tap(WidgetTester tester, String key) async {
    await tester.ensureVisible(find.byKey(Key(key)).first);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(Key(key)).first);
    await tester.pumpAndSettle();
  }

  /// Starts the app on the PIN screen and signs in: Home.
  Future<void> signIn(WidgetTester tester, FakeBankApi api, {MemoryStore? store}) async {
    await tester.pumpWidget(testApp(api, store: store));
    await tester.pumpAndSettle();
    if (!api.biometric) await typePin(tester, api.pin);
    expect(find.byKey(const Key('home-send')), findsOneWidget);
  }

  /// From Home, a TSh 15,000 send to Grace, up to the PIN sheet.
  Future<void> sendToGrace(WidgetTester tester) async {
    await tap(tester, 'home-send');
    await tester.enterText(find.byKey(const Key('to-number')), grace);
    await tester.enterText(find.byKey(const Key('amount')), '15,000');
    await tap(tester, 'continue');
    await tap(tester, 'confirm-send');
  }

  group('confirming a payment', () {
    testWidgets('the PIN: a wrong one shows the tries left, the right one sends with its token', (tester) async {
      final api = trustedAmina();
      await signIn(tester, api);
      await sendToGrace(tester);
      expect(find.byKey(const Key('confirm-pin')), findsOneWidget);
      expect(find.text('Confirm with your PIN'), findsOneWidget);
      expect(find.byKey(const Key('use-fingerprint')), findsNothing);

      await typePin(tester, '9999');
      expect(find.text('Wrong PIN. 4 tries left.'), findsOneWidget);
      expect(api.sends, isEmpty);

      await typePin(tester, api.pin);
      expect(find.byKey(const Key('confirm-pin')), findsNothing);
      expect(api.sends, hasLength(1));
      expect(api.usedConfirms.keys.single, startsWith('confirm-pin-'));
      expect(api.usedConfirms.values.single, api.sends.single.key);
      expect(find.byKey(const Key('transfer-result')), findsOneWidget);
    });

    testWidgets('backing out of the sheet sends nothing', (tester) async {
      final api = trustedAmina();
      await signIn(tester, api);
      await sendToGrace(tester);
      await tester.tapAt(const Offset(300, 20)); // the scrim
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('confirm-pin')), findsNothing);
      expect(api.sends, isEmpty);
      expect(find.byKey(const Key('confirm-send')), findsOneWidget);
    });

    testWidgets('the fingerprint signs in, and confirms without the PIN', (tester) async {
      final api = trustedAmina(fingerprint: true);
      await signIn(tester, api);
      expect(api.calls, contains('biometricLogin'));
      expect(api.calls, isNot(contains('pinLogin')));

      await sendToGrace(tester);
      expect(api.calls, contains('confirmBiometric'));
      expect(api.finger.reasons, ['Sign in to BOT', 'Confirm this payment']);
      expect(api.sends, hasLength(1));
      expect(find.byKey(const Key('transfer-result')), findsOneWidget);
    });

    testWidgets('a finger that doesn\'t match leaves the PIN pad, and a way to try again', (tester) async {
      final api = trustedAmina(fingerprint: true);
      api.finger.matches = false;
      await tester.pumpWidget(testApp(api));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('fingerprint-sign-in')), findsOneWidget);
      await typePin(tester, api.pin);
      expect(find.byKey(const Key('home-send')), findsOneWidget);
      await sendToGrace(tester);
      expect(find.byKey(const Key('use-fingerprint')), findsOneWidget);
      expect(api.sends, isEmpty);
      await typePin(tester, api.pin);
      expect(api.sends, hasLength(1));
    });

    testWidgets('five wrong PINs and BOT stops trusting the phone: signed out', (tester) async {
      final api = trustedAmina();
      await signIn(tester, api);
      await sendToGrace(tester);
      for (var i = 0; i < 5; i++) {
        await typePin(tester, '9999');
      }
      expect(find.byKey(const Key('confirm-pin')), findsNothing);
      expect(api.device, isNull);
      expect(api.sends, isEmpty);
      expect(find.text('I already bank with BOT'), findsOneWidget);
    });
  });

  group('the bell', () {
    testWidgets('a dot while anything is unread; opening the inbox reads it all', (tester) async {
      final now = DateTime.now();
      final api = trustedAmina();
      api.noticeList.addAll([
        note('n1', NoticeKind.money, 'Money in from Grace M.', now, link: 'account:acc1'),
        note('n2', NoticeKind.loans, 'Instalment in 3 days', now.subtract(const Duration(days: 1))),
        note('n3', NoticeKind.security, 'New sign-in', now.subtract(const Duration(days: 40)), read: true),
      ]);
      await signIn(tester, api);
      expect(find.byKey(const Key('bell-dot')), findsOneWidget);

      await tap(tester, 'bell');
      expect(find.text('Notifications'), findsOneWidget);
      expect(find.text('Money in from Grace M.'), findsOneWidget);
      expect(find.text('Today'), findsOneWidget);
      expect(find.text('Yesterday'), findsOneWidget);
      expect(find.text('Earlier'), findsOneWidget);
      expect(api.calls, contains('markNoticesRead'));

      await tap(tester, 'filter-loans');
      expect(find.text('Instalment in 3 days'), findsOneWidget);
      expect(find.text('Money in from Grace M.'), findsNothing);

      await tap(tester, 'filter-all');
      await tap(tester, 'notice-n1');
      expect(find.byKey(const Key('notice-n1')), findsNothing, reason: 'the account opened');

      await tester.tap(find.byType(BackButton).first);
      await tester.pumpAndSettle();
      await tester.tap(find.byType(BackButton).first);
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('bell-dot')), findsNothing);
    });

    testWidgets('nothing yet', (tester) async {
      final api = trustedAmina();
      await signIn(tester, api);
      expect(find.byKey(const Key('bell-dot')), findsNothing);
      await tap(tester, 'bell');
      expect(find.text('Nothing yet'), findsOneWidget);
      expect(api.calls, isNot(contains('markNoticesRead')));
    });

    testWidgets('in Kiswahili, the Swahili title', (tester) async {
      final api = trustedAmina();
      api.noticeList.add(note('n1', NoticeKind.money, 'Money in', DateTime.now()));
      await signIn(tester, api, store: MemoryStore({'locale': 'sw'}));
      await tap(tester, 'bell');
      expect(find.text('Taarifa'), findsOneWidget);
      expect(find.text('Money in (sw)'), findsOneWidget);
      expect(find.text('Money in, in full'), findsOneWidget, reason: 'no Swahili body: the English one');
    });

    testWidgets('pages as it scrolls', (tester) async {
      final api = trustedAmina();
      final now = DateTime.now();
      for (var i = 0; i < 45; i++) {
        api.noticeList.add(note('n$i', NoticeKind.money, 'Note $i', now.subtract(Duration(minutes: i)), read: true));
      }
      await signIn(tester, api);
      await tap(tester, 'bell');
      expect(api.noticeCalls, 1);
      await tester.scrollUntilVisible(
        find.byKey(const Key('notice-n44')),
        400,
        scrollable: find.byWidgetPredicate((w) => w is Scrollable && w.axisDirection == AxisDirection.down).last,
      );
      await tester.pumpAndSettle();
      expect(api.noticeCalls, 3);
      expect(find.byType(NotificationsScreen), findsOneWidget);
    });
  });

  group('Profile, Security', () {
    Future<void> openProfile(WidgetTester tester) async {
      await tap(tester, 'tab-profile');
    }

    testWidgets('fingerprint sign-in turns on with the finger and the PIN, and off', (tester) async {
      final api = trustedAmina();
      await signIn(tester, api);
      await openProfile(tester);
      await tap(tester, 'fingerprint-switch');
      expect(api.finger.reasons, ['Turn on fingerprint']);
      expect(find.text('Enter your PIN to turn it on.'), findsOneWidget);
      await typePin(tester, '9999');
      expect(find.text('Wrong PIN. 4 tries left.'), findsOneWidget);
      await typePin(tester, api.pin);
      expect(api.biometric, isTrue);
      expect(find.text('Fingerprint sign-in is on'), findsOneWidget);
      expect(tester.widget<Switch>(find.byKey(const Key('fingerprint-switch'))).value, isTrue);

      await tap(tester, 'fingerprint-switch');
      expect(api.biometric, isFalse);
      expect(tester.widget<Switch>(find.byKey(const Key('fingerprint-switch'))).value, isFalse);
    });

    testWidgets('no fingerprint on the phone, no switch', (tester) async {
      final api = trustedAmina();
      api.finger.enrolled = false;
      await signIn(tester, api);
      await openProfile(tester);
      expect(find.byKey(const Key('fingerprint-row')), findsNothing);
      expect(find.byKey(const Key('profile-security')), findsOneWidget);
    });

    testWidgets('changing the PIN: the current one, then a new one twice', (tester) async {
      final api = trustedAmina();
      await signIn(tester, api);
      await openProfile(tester);
      await tap(tester, 'profile-security');
      await tap(tester, 'change-pin');
      await typePin(tester, '1111');
      expect(find.text('Wrong PIN. 4 tries left.'), findsOneWidget);
      await typePin(tester, '4826');
      expect(find.byKey(const Key('new-pin')), findsOneWidget);
      await typePin(tester, '1357');
      await typePin(tester, '1357');
      expect(api.pin, '1357');
      expect(find.text('PIN changed'), findsOneWidget);
    });

    testWidgets('the phones: this one, and another to forget', (tester) async {
      final api = trustedAmina();
      api.phoneList.add(
        TrustedPhone(id: 'p2', name: 'BOT on iPhone', createdAt: DateTime(2026, 11), lastUsedAt: DateTime(2026, 12)),
      );
      await signIn(tester, api);
      await openProfile(tester);
      await tap(tester, 'profile-security');
      expect(find.text('This phone'), findsOneWidget);
      expect(find.text('BOT on iPhone'), findsOneWidget);
      await tap(tester, 'forget-p2');
      expect(find.text('Forget BOT on iPhone?'), findsOneWidget);
      await tap(tester, 'confirm-forget-other');
      expect(api.calls, contains('forgetPhone:p2'));
      expect(find.text('BOT on iPhone'), findsNothing);
    });
  });
}
