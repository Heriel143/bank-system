import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/theme.dart';

/// WCAG relative luminance, and the contrast between two colours.
double _luminance(Color c) {
  double ch(double v) => v <= 0.03928 ? v / 12.92 : math.pow((v + 0.055) / 1.055, 2.4).toDouble();
  return 0.2126 * ch(c.r) + 0.7152 * ch(c.g) + 0.0722 * ch(c.b);
}

double contrast(Color a, Color b) {
  final la = _luminance(a), lb = _luminance(b);
  return (math.max(la, lb) + 0.05) / (math.min(la, lb) + 0.05);
}

/// A translucent colour, laid over the ground it sits on.
Color over(Color top, Color ground) => Color.alphaBlend(top, ground);

void main() {
  for (final brightness in Brightness.values) {
    group(brightness.name, () {
      final theme = buildTheme(brightness);
      final c = theme.colorScheme;
      final bot = theme.extension<BotColors>()!;
      final paper = theme.cardTheme.color!;
      final frosted = over(bot.frostedFill, c.surface);

      // Text a customer reads, at body size: at least 4.5:1.
      final body = <String, (Color, Color)>{
        'text on the ground': (c.onSurface, c.surface),
        'secondary text on the ground': (c.onSurfaceVariant, c.surface),
        'text on a card': (c.onSurface, paper),
        'secondary text on a card': (c.onSurfaceVariant, paper),
        'text on a frosted card': (c.onSurface, frosted),
        'secondary text on a frosted card': (c.onSurfaceVariant, frosted),
        'money in on a card': (bot.moneyIn, paper),
        'money in on the ground': (bot.moneyIn, c.surface),
        'a button': (c.onPrimary, c.primary),
        'an error': (c.error, c.surface),
        'an error box': (c.onErrorContainer, c.errorContainer),
        'a snack bar': (c.onInverseSurface, c.inverseSurface),
        'a snack bar action': (theme.snackBarTheme.actionTextColor!, c.inverseSurface),
        'a sage pill': (bot.sage.foreground, bot.sage.background),
        'a lilac pill': (bot.lilac.foreground, bot.lilac.background),
        'a peach pill': (bot.peach.foreground, bot.peach.background),
        'an overdue pill': (bot.overdue.foreground, bot.overdue.background),
        'the active tab, ink on a sand pill': (BotTokens.ink, BotTokens.sand),
      };
      for (final MapEntry(key: name, value: (fg, bg)) in body.entries) {
        test('$name: 4.5:1', () => expect(contrast(fg, bg), greaterThanOrEqualTo(4.5), reason: name));
      }

      // Large text and icons: 3:1.
      final large = <String, (Color, Color)>{
        'ink 3, large, on the ground': (bot.ink3, c.surface),
        'a tab icon on the tab bar': (bot.tabIcon, bot.tabBar),
        'an input border on a card': (c.onSurface, paper),
      };
      for (final MapEntry(key: name, value: (fg, bg)) in large.entries) {
        test('$name: 3:1', () => expect(contrast(fg, bg), greaterThanOrEqualTo(3), reason: name));
      }
    });
  }

  test('the type is Plus Jakarta Sans, figures light', () {
    final t = buildTheme(Brightness.light).textTheme;
    expect(t.bodyMedium!.fontFamily, BotTokens.font);
    expect(t.displayMedium!.fontWeight, FontWeight.w300);
    expect(t.headlineMedium!.fontWeight, FontWeight.w600);
  });
}
