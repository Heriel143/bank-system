import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../common.dart';
import 'big_amount.dart';
import 'surfaces.dart';

/// Asks before money moves: the amount (none when it's free), what it comes
/// to, and one button.
/// True when the customer confirms.
Future<bool> showConfirmSheet(
  BuildContext context, {
  required String title,
  required int amount,
  required String currency,
  required List<(String, String)> rows,
  required String confirmLabel,
  String? note,
}) async {
  final ok = await showModalBottomSheet<bool>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (context) {
      final theme = Theme.of(context);
      return SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
        child: Column(
          key: const Key('confirm-sheet'),
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(title, style: theme.textTheme.titleMedium),
            // Nothing to pay, like a virtual card: the rows say Free.
            if (amount > 0) ...[const SizedBox(height: 12), BigAmount(amount, currency)],
            const SizedBox(height: 20),
            SolidCard(
              child: Column(
                children: [for (final (label, value) in rows) ValueRow(label: label, value: value)],
              ),
            ),
            if (note != null) ...[const SizedBox(height: 12), Text(note, style: theme.textTheme.bodySmall)],
            const SizedBox(height: 24),
            SizedBox(
              width: double.infinity,
              child: FilledButton(
                key: const Key('confirm-button'),
                onPressed: () => Navigator.of(context).pop(true),
                child: Text(confirmLabel),
              ),
            ),
          ],
        ),
      );
    },
  );
  return ok ?? false;
}

/// Done: an icon in the glow, what happened, the amount, the details, and a
/// reference the customer can copy or share.
class ReceiptView extends StatelessWidget {
  const ReceiptView({
    super.key,
    required this.title,
    required this.body,
    required this.amount,
    required this.currency,
    required this.rows,
    required this.onDone,
    this.reference,
    this.icon = Icons.check,
    this.iconColor,
    this.onShare,
    this.doneKey = const Key('receipt-done'),
    this.more = const [],
  });

  final String title, body;
  final int amount;
  final String currency;

  /// Usually [ValueRow]s.
  final List<Widget> rows;
  final String? reference;
  final IconData icon;

  /// The icon's circle; the primary colour by default.
  final Color? iconColor;
  final VoidCallback onDone;
  final Key doneKey;

  /// Shares the receipt as text; no button when null.
  final VoidCallback? onShare;

  /// Under Done: another way on, like the list of transfers.
  final List<Widget> more;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final c = theme.colorScheme;
    final l = context.l10n;
    final circle = iconColor ?? c.primary;
    return GlowBackground(
      height: 360,
      child: SafeArea(
        child: FormWidth(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(24, 32, 24, 24),
            children: [
              Center(
                child: Container(
                  width: 72,
                  height: 72,
                  decoration: BoxDecoration(color: circle, shape: BoxShape.circle),
                  child: Icon(
                    icon,
                    size: 32,
                    color: ThemeData.estimateBrightnessForColor(circle) == Brightness.dark
                        ? Colors.white
                        : Colors.black,
                  ),
                ),
              ),
              const SizedBox(height: 20),
              Semantics(
                header: true,
                child: Text(title, style: theme.textTheme.headlineMedium, textAlign: TextAlign.center),
              ),
              const SizedBox(height: 6),
              Text(
                body,
                style: theme.textTheme.bodyMedium?.copyWith(color: c.onSurfaceVariant),
                textAlign: TextAlign.center,
              ),
              const SizedBox(height: 20),
              Center(
                child: FittedBox(fit: BoxFit.scaleDown, child: BigAmount(amount, currency)),
              ),
              const SizedBox(height: 24),
              FrostedCard(
                child: Column(
                  children: [
                    ...rows,
                    if (reference != null) ...[
                      const Divider(height: 20),
                      Row(
                        children: [
                          Expanded(child: Text(l.receiptReference, style: theme.textTheme.bodyMedium)),
                          Flexible(
                            child: SelectableText(
                              reference!,
                              key: const Key('receipt-reference'),
                              style: theme.textTheme.labelLarge,
                              maxLines: 1,
                            ),
                          ),
                          IconButton(
                            tooltip: l.copyReference,
                            icon: const Icon(Icons.copy, size: 18),
                            onPressed: () async {
                              await Clipboard.setData(ClipboardData(text: reference!));
                              if (context.mounted) {
                                ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l.copied)));
                              }
                            },
                          ),
                        ],
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 24),
              if (onShare != null) ...[
                OutlinedButton.icon(
                  onPressed: onShare,
                  icon: const Icon(Icons.ios_share, size: 18),
                  label: Text(l.receiptShare),
                ),
                const SizedBox(height: 12),
              ],
              FilledButton(key: doneKey, onPressed: onDone, child: Text(l.done)),
              ...more,
            ],
          ),
        ),
      ),
    );
  }
}
