import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../theme.dart';
import '../../util/money.dart';
import '../common.dart';

/// The Send keypad: digits, a point and delete, writing into [controller] as
/// plain text that [parseMoney] reads. Quick amounts, in minor units, sit in
/// chips above it. The amount's checks stay with the form that owns it.
class AmountKeypad extends StatelessWidget {
  const AmountKeypad({
    super.key,
    required this.controller,
    this.currency = 'TZS',
    this.quickAmounts = const [],
    this.onChanged,
  });

  final TextEditingController controller;
  final String currency;
  final List<int> quickAmounts;
  final ValueChanged<String>? onChanged;

  void _press(String key) {
    final next = keypadInput(controller.text, key, currency: currency);
    if (next == controller.text) return;
    HapticFeedback.selectionClick();
    controller.text = next;
    onChanged?.call(next);
  }

  void _set(int minor) {
    controller.text = keypadText(minor, currency);
    onChanged?.call(controller.text);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final l = context.l10n;
    Widget key(String k, {Widget? child, String? label}) => Expanded(
      child: Padding(
        padding: const EdgeInsets.all(4),
        child: Semantics(
          button: true,
          label: label ?? k,
          excludeSemantics: true,
          child: Material(
            color: theme.cardTheme.color,
            borderRadius: BorderRadius.circular(BotTokens.radiusMd),
            child: InkWell(
              key: Key('key-$k'),
              borderRadius: BorderRadius.circular(BotTokens.radiusMd),
              onTap: () => _press(k),
              child: SizedBox(
                height: 56,
                child: Center(
                  child: child ?? Text(k, style: theme.textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.w500)),
                ),
              ),
            ),
          ),
        ),
      ),
    );
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (quickAmounts.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Wrap(
              spacing: 8,
              runSpacing: 8,
              alignment: WrapAlignment.center,
              children: [
                for (final a in quickAmounts)
                  ActionChip(
                    key: Key('quick-$a'),
                    label: Text(formatMoney(a, currency).replaceAll(RegExp(r'\.00$'), '')),
                    onPressed: () => _set(a),
                  ),
              ],
            ),
          ),
        for (final row in const [
          ['1', '2', '3'],
          ['4', '5', '6'],
          ['7', '8', '9'],
        ])
          Row(children: [for (final k in row) key(k)]),
        Row(
          children: [
            key('.'),
            key('0'),
            key('back', label: l.keypadDelete, child: const Icon(Icons.backspace_outlined, size: 22)),
          ],
        ),
      ],
    );
  }
}
