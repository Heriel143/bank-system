import 'package:flutter/material.dart';

import '../../theme.dart';

/// Which of the four pill styles: current or done, next, waiting, overdue.
enum PillTone { sage, lilac, peach, overdue }

class StatusPill extends StatelessWidget {
  const StatusPill(this.label, {super.key, this.tone = PillTone.sage});

  final String label;
  final PillTone tone;

  @override
  Widget build(BuildContext context) {
    final bot = context.bot;
    final c = switch (tone) {
      PillTone.sage => bot.sage,
      PillTone.lilac => bot.lilac,
      PillTone.peach => bot.peach,
      PillTone.overdue => bot.overdue,
    };
    return DecoratedBox(
      decoration: ShapeDecoration(color: c.background, shape: const StadiumBorder()),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        child: Text(label, style: Theme.of(context).textTheme.labelSmall?.copyWith(color: c.foreground)),
      ),
    );
  }
}
