import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';

import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(1000, 2400)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> tap(WidgetTester tester, String key) async {
    final f = find.byKey(Key(key));
    await tester.ensureVisible(f.first);
    await tester.pumpAndSettle();
    await tester.tap(f.first);
    await tester.pumpAndSettle();
  }

  Future<void> openCards(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-profile');
    await tap(tester, 'profile-cards');
  }

  BankCard virtual({bool frozen = false}) => BankCard(
    id: 'cv1',
    accountId: 'acc1',
    kind: CardKind.virtual,
    last4: '4821',
    expMonth: 11,
    expYear: 2029,
    name: 'AMINA J.',
    status: CardStatus.active,
    frozen: frozen,
  );

  bool switchOn(WidgetTester tester, String key) => tester.widget<SwitchListTile>(find.byKey(Key(key))).value;

  testWidgets('none yet: get a virtual card, free, with the PIN', (tester) async {
    final api = aminaBank();
    await openCards(tester, api);
    expect(find.byKey(const Key('card-none')), findsOneWidget);
    await tap(tester, 'card-get');
    expect(find.text('Free'), findsWidgets);
    await tap(tester, 'new-card-go');
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('newCard:virtual:acc1:'));
    expect(find.text('•••• •••• •••• 4821'), findsOneWidget);
    expect(find.byKey(const Key('card-reveal')), findsOneWidget);
    // A virtual card has no PIN to change, and doesn't tap.
    expect(find.byKey(const Key('card-pin')), findsNothing);
    expect(find.byKey(const Key('card-contactless')), findsNothing);
  });

  testWidgets('show details: after the PIN, for 30 seconds, and copied', (tester) async {
    final api = aminaBank()..cardList.add(virtual());
    final copied = <String>[];
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied.add((call.arguments as Map)['text'] as String);
      return null;
    });
    await openCards(tester, api);
    await tap(tester, 'card-reveal');
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('revealCard:cv1'));
    expect(find.text('9834 0100 0000 4821'), findsOneWidget);
    expect(find.text('CVV 714'), findsOneWidget);
    await tap(tester, 'card-copy');
    expect(copied, ['9834010000004821']);

    await tester.pump(const Duration(seconds: 31));
    await tester.pumpAndSettle();
    expect(find.text('9834 0100 0000 4821'), findsNothing);
    expect(find.text('•••• •••• •••• 4821'), findsOneWidget);

    // Shown again, then gone when the app goes to the background.
    await tap(tester, 'card-reveal');
    await confirmPinIfAsked(tester);
    expect(find.byKey(const Key('card-cvv')), findsOneWidget);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('card-cvv')), findsNothing);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
  });

  testWidgets('freeze takes a tap; unfreeze takes the PIN', (tester) async {
    final api = aminaBank()..cardList.add(virtual());
    await openCards(tester, api);
    await tap(tester, 'card-freeze');
    expect(find.byKey(const Key('confirm-pin')), findsNothing);
    expect(api.calls, contains('setCardControls:cv1:frozen=true'));
    expect(find.byKey(const Key('card-frozen')), findsOneWidget);

    await tap(tester, 'card-freeze');
    expect(find.byKey(const Key('confirm-pin')), findsOneWidget);
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('setCardControls:cv1:frozen=false'));
    expect(find.byKey(const Key('card-frozen')), findsNothing);
  });

  testWidgets('a switch that fails goes back as it was', (tester) async {
    final api = aminaBank()..cardList.add(virtual());
    await openCards(tester, api);
    expect(switchOn(tester, 'card-online'), isTrue);
    api.nextCardError = const ApiException(code: 'cards_unavailable', message: 'down', status: 503);
    await tap(tester, 'card-online');
    expect(switchOn(tester, 'card-online'), isTrue);
    expect(find.text("Cards can't be reached right now. Try again in a minute."), findsOneWidget);

    // Off, then on again with the PIN; abroad on with the PIN.
    await tap(tester, 'card-online');
    expect(switchOn(tester, 'card-online'), isFalse);
    await tap(tester, 'card-abroad');
    await confirmPinIfAsked(tester);
    expect(switchOn(tester, 'card-abroad'), isTrue);
    expect(api.calls, containsAll(['setCardControls:cv1:online=false', 'setCardControls:cv1:abroad=true']));
  });

  testWidgets('activity: pending first, declines with why, and today\'s spend', (tester) async {
    final api = aminaBank()
      ..cardList.add(virtual())
      ..cardSpent = 6450000
      ..cardActivity['cv1'] = [
        CardPayment(
          id: 'p2',
          merchant: 'Safari Gear Ltd',
          amount: 2563000,
          shopAmount: 1000,
          shopCurrency: 'USD',
          status: CardPaymentStatus.declined,
          reason: 'abroad_off',
          createdAt: DateTime(2026, 12, 17, 11),
        ),
        CardPayment(
          id: 'p1',
          merchant: 'Zanzi Online Store',
          amount: 6450000,
          status: CardPaymentStatus.held,
          createdAt: DateTime(2026, 12, 17, 10),
        ),
      ];
    await openCards(tester, api);
    expect(find.text('TSh 64,500.00 of TSh 1,000,000.00'), findsOneWidget);
    final pending = tester.getTopLeft(find.byKey(const Key('card-payment-p1')));
    final declined = tester.getTopLeft(find.byKey(const Key('card-payment-p2')));
    expect(pending.dy, lessThan(declined.dy));
    expect(find.text('Pending'), findsOneWidget);
    expect(find.textContaining('use abroad is off'), findsOneWidget);
    expect(find.textContaining(r'US$'), findsOneWidget);
  });

  testWidgets('physical: ordered, then ready, switched on with its last 4 and a PIN', (tester) async {
    final api = aminaBank();
    await openCards(tester, api);
    await tap(tester, 'card-kind-physical');
    await tap(tester, 'card-get');
    expect(find.byKey(const Key('new-card-branch')), findsOneWidget);
    expect(find.text('TSh 5,000.00'), findsWidgets);
    await tap(tester, 'new-card-go');
    expect(find.byKey(const Key('confirm-sheet')), findsOneWidget);
    await tap(tester, 'confirm-button');
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('newCard:physical:acc1:b1'));
    expect(find.byKey(const Key('card-ordered')), findsOneWidget);
    expect(find.byKey(const Key('card-reveal')), findsNothing);

    // At the branch now.
    final c = api.cardList.first;
    api.cardList[0] = BankCard(
      id: c.id,
      accountId: c.accountId,
      kind: c.kind,
      last4: c.last4,
      expMonth: c.expMonth,
      expYear: c.expYear,
      status: CardStatus.ready,
      branch: c.branch,
    );
    await tester.tap(find.byType(BackButton));
    await tester.pumpAndSettle();
    await tap(tester, 'profile-cards');
    await tap(tester, 'card-kind-physical');
    await tap(tester, 'card-activate');

    await tester.enterText(find.byKey(const Key('card-last4')), '0000');
    await tester.enterText(find.byKey(const Key('card-pin-1')), '2580');
    await tester.enterText(find.byKey(const Key('card-pin-2')), '2581');
    await tap(tester, 'card-pin-go');
    expect(find.text("The two PINs aren't the same"), findsOneWidget);

    await tester.enterText(find.byKey(const Key('card-pin-2')), '2580');
    await tap(tester, 'card-pin-go');
    await confirmPinIfAsked(tester);
    expect(find.text("Those aren't the last 4 digits on the card."), findsOneWidget);

    await tester.enterText(find.byKey(const Key('card-last4')), c.last4);
    await tap(tester, 'card-pin-go');
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('activateCard:${c.id}:${c.last4}'));
    expect(find.text('Card switched on'), findsOneWidget);
    expect(find.byKey(const Key('card-pin')), findsOneWidget);
    expect(find.byKey(const Key('card-contactless')), findsOneWidget);

    // A new PIN: an easy one is refused.
    await tap(tester, 'card-pin');
    await tester.enterText(find.byKey(const Key('card-pin-1')), '1234');
    await tester.enterText(find.byKey(const Key('card-pin-2')), '1234');
    await tap(tester, 'card-pin-go');
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('setCardPin:${c.id}'));
    expect(find.byKey(const Key('card-pin-go')), findsOneWidget);
  });

  testWidgets('replace gives a new number; cancel ends it', (tester) async {
    final api = aminaBank()..cardList.add(virtual());
    await openCards(tester, api);
    await tap(tester, 'card-replace');
    await tap(tester, 'card-replace-yes');
    await confirmPinIfAsked(tester);
    expect(api.calls, contains('replaceCard:cv1'));
    expect(find.text('•••• •••• •••• 4821'), findsNothing);
    final fresh = api.cardList.first;
    expect(find.text('•••• •••• •••• ${fresh.last4}'), findsOneWidget);

    await tap(tester, 'card-cancel');
    await tap(tester, 'card-cancel-yes');
    expect(api.calls, contains('cancelCard:${fresh.id}'));
    expect(find.byKey(const Key('card-none')), findsOneWidget);
  });
}
