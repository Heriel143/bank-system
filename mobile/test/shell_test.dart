import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/widgets/bot/bot.dart';

import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';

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

  Future<void> tap(WidgetTester tester, String key) async {
    await tester.tap(find.byKey(Key(key)));
    await tester.pumpAndSettle();
  }

  testWidgets('five tabs; each opens its screen, under one bar', (tester) async {
    await tester.pumpWidget(testApp(aminaBank()));
    await tester.pumpAndSettle();
    expect(find.byType(BotTabBar), findsOneWidget);
    expect(find.text('Hello, Amina'), findsOneWidget);

    await tap(tester, 'tab-pay');
    expect(find.byKey(const Key('pay-tile-bot')), findsOneWidget);
    await tap(tester, 'tab-loans');
    expect(find.text('Loans'), findsWidgets);
    await tap(tester, 'tab-statement');
    expect(find.text('Statement'), findsWidgets);
    await tap(tester, 'tab-profile');
    expect(find.byKey(const Key('profile-accounts')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('a detail screen opens over the tabs, without the bar, and back returns to its tab', (tester) async {
    await tester.pumpWidget(testApp(aminaBank()));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-pay');
    await tester.scrollUntilVisible(find.byKey(const Key('pay-recipients')), 200);
    await tester.pumpAndSettle();
    await tap(tester, 'pay-recipients');
    expect(find.byType(BotTabBar), findsNothing);
    await tester.pageBack();
    await tester.pumpAndSettle();
    expect(find.byType(BotTabBar), findsOneWidget);
    expect(find.byKey(const Key('pay-tile-bot')), findsOneWidget);
  });

  testWidgets('a tab keeps its place while another is open', (tester) async {
    await tester.pumpWidget(testApp(aminaBank()));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -200));
    await tester.pumpAndSettle();
    final scrolled = tester.state<ScrollableState>(find.byType(Scrollable).first).position.pixels;
    await tap(tester, 'tab-pay');
    await tap(tester, 'tab-home');
    expect(tester.state<ScrollableState>(find.byType(Scrollable).first).position.pixels, scrolled);
  });

  testWidgets('the current tab is named for screen readers; the others too', (tester) async {
    final handle = tester.ensureSemantics();
    await tester.pumpWidget(testApp(aminaBank()));
    await tester.pumpAndSettle();
    for (final name in ['Home', 'Pay', 'Loans', 'Statement', 'Profile']) {
      expect(find.bySemanticsLabel(name), findsWidgets, reason: name);
    }
    handle.dispose();
  });
}
