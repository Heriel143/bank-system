import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/screens/home_screen.dart';
import 'package:kilele_bank/widgets/bot/sheets.dart';

import 'support/widget_host.dart';

Entry line({bool pending = false}) => Entry(
  id: 1,
  description: 'Card •••• 8719, Zanzi Online Store',
  direction: 'debit',
  amount: 500000,
  currency: 'TZS',
  at: DateTime.utc(2026, 12, 25, 18, 2),
  pending: pending,
);

void main() {
  test('pending comes from the API, and is false when missing', () {
    final json = {
      'id': 1,
      'description': 'x',
      'direction': 'debit',
      'amount': 1,
      'currency': 'TZS',
      'at': '2026-12-25T18:02:00Z',
    };
    expect(Entry.fromJson(json).pending, isFalse);
    expect(Entry.fromJson({...json, 'pending': true}).pending, isTrue);
  });

  testWidgets('a card payment not yet settled says Pending', (tester) async {
    await tester.pumpWidget(host(EntryTile(entry: line(pending: true))));
    expect(find.textContaining('Pending · '), findsOneWidget);
    await tester.pumpWidget(host(EntryTile(entry: line()), locale: const Locale('sw')));
    expect(find.textContaining('Inasubiri'), findsNothing);
  });

  testWidgets('nothing to pay shows no TSh 0.00 on the confirm sheet', (tester) async {
    Future<void> open(int amount) async {
      await tester.pumpWidget(
        host(
          Builder(
            builder: (context) => TextButton(
              onPressed: () => showConfirmSheet(
                context,
                title: 'Get a virtual card',
                amount: amount,
                currency: 'TZS',
                rows: const [('Fee', 'Free')],
                confirmLabel: 'Get it',
              ),
              child: const Text('open'),
            ),
          ),
        ),
      );
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
    }

    await open(0);
    expect(find.textContaining('0.00'), findsNothing);
    expect(find.text('Free'), findsOneWidget);
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();
    await open(500000);
    expect(find.textContaining('5,000'), findsOneWidget);
  });
}
