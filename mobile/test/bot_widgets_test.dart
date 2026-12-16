import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/theme.dart';
import 'package:kilele_bank/util/money.dart';
import 'package:kilele_bank/widgets/bot/bot.dart';
import 'package:kilele_bank/widgets/common.dart';

import 'support/widget_host.dart';

void main() {
  group('keypad input', () {
    String type(String keys) {
      var s = '';
      for (final k in keys.split(' ')) {
        s = keypadInput(s, k);
      }
      return s;
    }

    test('digits, a point, two decimals at most', () {
      expect(type('1 5 0 0 0'), '15000');
      expect(type('1 5 . 5 0 7'), '15.50');
      expect(type('. 5'), '0.5');
      expect(type('1 . . 2'), '1.2');
    });
    test('no leading zeros; delete', () {
      expect(type('0 0 7'), '7');
      expect(type('1 2 back'), '1');
      expect(type('back'), '');
    });
    test('twelve whole digits at most', () {
      expect(type(List.filled(14, '9').join(' ')), '999999999999');
    });
    test('what it writes, parseMoney reads', () {
      for (final minor in [0, 5, 150000, 1500050, 99999999]) {
        expect(parseMoney(keypadText(minor, 'TZS'), 'TZS'), minor);
      }
      expect(keypadText(1500050, 'TZS'), '15000.5');
      expect(keypadText(1500000, 'TZS'), '15000');
    });
  });

  test('money parts', () {
    final p = moneyParts(322939000, 'TZS');
    expect((p.symbol, p.whole, p.fraction, p.negative), ('TSh', '3,229,390', '.00', false));
    expect(moneyParts(-150, 'USD').negative, isTrue);
  });

  testWidgets('the keypad writes into the controller, and quick amounts set it', (tester) async {
    final controller = TextEditingController();
    final changes = <String>[];
    await tester.pumpWidget(
      host(
        SingleChildScrollView(
          child: AmountKeypad(controller: controller, quickAmounts: const [1000000, 5000000], onChanged: changes.add),
        ),
      ),
    );
    for (final k in ['2', '0', '.', '5', 'back']) {
      await tester.tap(find.byKey(Key('key-$k')));
    }
    expect(controller.text, '20.');
    await tester.tap(find.byKey(const Key('quick-5000000')));
    expect(controller.text, '50000');
    expect(changes.last, '50000');
    expect(find.text('TSh 10,000'), findsOneWidget);
    expect(find.bySemanticsLabel('Delete'), findsOneWidget);
  });

  testWidgets('a big amount reads as one figure', (tester) async {
    final handle = tester.ensureSemantics();
    await tester.pumpWidget(host(const BigAmount(322939000, 'TZS')));
    expect(find.bySemanticsLabel('TSh 3,229,390.00'), findsOneWidget);
    await tester.pumpWidget(host(const BigAmount(322939000, 'TZS', hidden: true)));
    expect(find.textContaining('3,229,390'), findsNothing);
    handle.dispose();
  });

  testWidgets('pills use their tone\'s colours', (tester) async {
    await tester.pumpWidget(host(const StatusPill('Overdue', tone: PillTone.overdue)));
    final text = tester.widget<Text>(find.text('Overdue'));
    expect(text.style?.color, BotColors.light.overdue.foreground);
  });

  testWidgets('a step header shows its step and bar', (tester) async {
    await tester.pumpWidget(host(const StepHeader(title: 'Create a PIN', step: 2, stepLabel: 'Step 2 of 3')));
    expect(find.text('Step 2 of 3'), findsOneWidget);
    expect(find.text('Create a PIN'), findsOneWidget);
  });

  testWidgets('an empty state with its action', (tester) async {
    var tapped = false;
    await tester.pumpWidget(
      host(
        EmptyState(
          icon: Icons.people_outline,
          title: 'No recipients yet',
          body: 'Add someone you send to often.',
          action: 'Add a recipient',
          onAction: () => tapped = true,
        ),
      ),
    );
    await tester.tap(find.text('Add a recipient'));
    expect(tapped, isTrue);
  });

  testWidgets('initials', (tester) async {
    expect(Initials.of('Baraka  Kweka'), 'BK');
    expect(Initials.of('neema'), 'N');
    expect(Initials.of(' '), '?');
  });

  testWidgets('the confirm sheet answers true only on confirm', (tester) async {
    late BuildContext ctx;
    await tester.pumpWidget(
      host(
        Builder(
          builder: (c) {
            ctx = c;
            return const SizedBox();
          },
        ),
      ),
    );
    Future<bool> open() => showConfirmSheet(
      ctx,
      title: 'Send to Grace Mushi',
      amount: 5000000,
      currency: 'TZS',
      rows: const [('Fee', 'TSh 1,000.00'), ('Left after', 'TSh 2,000.00')],
      confirmLabel: 'Send',
    );
    var answer = open();
    await tester.pumpAndSettle();
    expect(find.text('Left after'), findsOneWidget);
    await tester.tap(find.byKey(const Key('confirm-button')));
    await tester.pumpAndSettle();
    expect(await answer, isTrue);

    answer = open();
    await tester.pumpAndSettle();
    await tester.tapAt(const Offset(10, 10)); // the scrim
    await tester.pumpAndSettle();
    expect(await answer, isFalse);
  });

  testWidgets('a receipt copies its reference', (tester) async {
    String? copied;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied = (call.arguments as Map)['text'] as String;
      return null;
    });
    var done = false;
    await tester.pumpWidget(
      host(
        ReceiptView(
          title: 'Sent',
          body: 'Grace has it now.',
          amount: 5000000,
          currency: 'TZS',
          rows: const [ValueRow(label: 'To', value: 'Grace Mushi')],
          reference: 'TRF-7Q2K',
          onDone: () => done = true,
        ),
      ),
    );
    await tester.tap(find.byTooltip('Copy reference'));
    await tester.pump();
    expect(copied, 'TRF-7Q2K');
    expect(find.text('Copied'), findsOneWidget);
    await tester.tap(find.byKey(const Key('receipt-done')));
    expect(done, isTrue);
  });

  for (final b in Brightness.values) {
    testWidgets('the cards and glow lay out in ${b.name}', (tester) async {
      await tester.pumpWidget(
        host(
          brightness: b,
          const GlowBackground(
            child: Padding(
              padding: EdgeInsets.all(20),
              child: Column(
                children: [
                  FrostedCard(child: BigAmount(322939000, 'TZS')),
                  SolidCard(
                    child: BotTile(
                      title: 'Grace Mushi',
                      subtitle: 'Transfer',
                      icon: Icons.north_east,
                      trailing: Text('−TSh 50,000'),
                    ),
                  ),
                  ActionCircle(icon: Icons.north_east, label: 'Send', primary: true, onTap: _noop),
                ],
              ),
            ),
          ),
        ),
      );
      expect(tester.takeException(), isNull);
    });
  }

  testWidgets('a frosted card blurs only over the glow', (tester) async {
    await tester.pumpWidget(host(const FrostedCard(child: Text('off'))));
    expect(find.byType(BackdropFilter), findsNothing);
    await tester.pumpWidget(host(const GlowBackground(child: FrostedCard(child: Text('on')))));
    expect(find.byType(BackdropFilter), findsOneWidget);
  });
}

void _noop() {}
