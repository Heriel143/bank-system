import 'package:flutter/material.dart';

import '../../theme.dart';
import '../../util/money.dart';

/// A figure as the System board sets it: light and large, a small "TSh" and
/// dimmed cents. Screen readers hear it whole, as [formatMoney] writes it.
class BigAmount extends StatelessWidget {
  const BigAmount(this.minor, this.currency, {super.key, this.size = 42, this.color, this.hidden = false});

  final int minor;
  final String currency;
  final double size;
  final Color? color;

  /// Dots in place of the figure, for "hide balance".
  final bool hidden;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final ink = color ?? theme.colorScheme.onSurface;
    final p = moneyParts(minor, currency);
    final figure = TextStyle(
      fontFamily: BotTokens.font,
      fontSize: size,
      fontWeight: FontWeight.w300,
      letterSpacing: size * -0.03,
      height: 1,
      color: ink,
    );
    final symbol = figure.copyWith(fontSize: size * 0.43, fontWeight: FontWeight.w500, letterSpacing: 0);
    return Semantics(
      label: hidden ? null : formatMoney(minor, currency),
      excludeSemantics: !hidden,
      child: Text.rich(
        TextSpan(
          children: [
            TextSpan(text: '${p.symbol} ', style: symbol),
            if (hidden)
              TextSpan(text: '••••••', style: figure)
            else ...[
              TextSpan(text: '${p.negative ? '−' : ''}${p.whole}', style: figure),
              TextSpan(
                text: p.fraction,
                style: figure.copyWith(color: context.bot.ink3),
              ),
            ],
          ],
        ),
        maxLines: 1,
        overflow: TextOverflow.fade,
        softWrap: false,
      ),
    );
  }
}
