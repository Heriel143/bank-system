import 'package:flutter/material.dart';

/// BOT's design tokens: the values on the canvas's System board, and the dark
/// ones from its dark Home board. Screens read colours through the theme
/// ([ColorScheme] and [BotColors]), not from here, so dark mode follows.
abstract final class BotTokens {
  // Light.
  static const sand = Color(0xFFF3EEE6); // the ground
  static const ink = Color(0xFF181512); // text, buttons
  static const ink2 = Color(0xFF5E554C); // secondary text
  static const ink3 = Color(0xFF8A7F74); // large text only: 3.5:1 on sand
  static const paper = Color(0xFFFFFFFF); // solid cards
  static const line = Color(0xFFEDE6DB); // dividers, tracks
  static const peach = Color(0xFFF4B184); // glow
  static const lilac = Color(0xFFC99BE0); // glow
  static const ember = Color(0xFFD2783F); // the brand dot
  static const moneyIn = Color(0xFF2E6B3A); // credits

  // Dark.
  static const night = Color(0xFF14110E);
  static const nightPaper = Color(0xFF201C18);
  static const nightLine = Color(0xFF2C2722); // also the tab bar
  static const nightInk2 = Color(0xFFD9CFC2);
  static const nightInk3 = Color(0xFFA39889);
  static const nightMoneyIn = Color(0xFF8CCB97);

  // Radii.
  static const radiusSm = 12.0; // inputs, icon squares
  static const radiusMd = 20.0; // solid cards
  static const radiusLg = 28.0; // frosted cards, sheets

  // Spacing.
  static const s1 = 4.0, s2 = 8.0, s3 = 12.0, s4 = 16.0, s5 = 20.0, s6 = 24.0;

  /// Buttons are pills this tall: more than the 44 a thumb needs.
  static const buttonHeight = 56.0;

  static const font = 'PlusJakartaSans';
}

/// A status pill's two colours.
@immutable
class PillColors {
  const PillColors(this.background, this.foreground);
  final Color background, foreground;
}

/// The colours Material's [ColorScheme] has no slot for.
@immutable
class BotColors extends ThemeExtension<BotColors> {
  const BotColors({
    required this.glowA,
    required this.glowB,
    required this.glowOpacity,
    required this.moneyIn,
    required this.ink3,
    required this.frostedFill,
    required this.frostedBorder,
    required this.tabBar,
    required this.tabIcon,
    required this.sage,
    required this.lilac,
    required this.peach,
    required this.overdue,
  });

  final Color glowA, glowB;
  final double glowOpacity;
  final Color moneyIn;
  final Color ink3; // large text only
  final Color frostedFill, frostedBorder;
  final Color tabBar, tabIcon;

  /// Current or done; next; waiting; overdue.
  final PillColors sage, lilac, peach, overdue;

  static const light = BotColors(
    glowA: BotTokens.peach,
    glowB: BotTokens.lilac,
    glowOpacity: 0.55,
    moneyIn: BotTokens.moneyIn,
    ink3: BotTokens.ink3,
    frostedFill: Color(0x8CFFFFFF), // white 55%
    frostedBorder: Color(0xD9FFFFFF), // white 85%
    tabBar: BotTokens.ink,
    tabIcon: Color(0xFFCFC6BA),
    sage: PillColors(Color(0xFFDCEBDD), Color(0xFF23512C)),
    lilac: PillColors(Color(0xFFEFE3F4), Color(0xFF5B2D6B)),
    peach: PillColors(Color(0xFFFBE7D8), Color(0xFF7A3B12)),
    overdue: PillColors(Color(0xFFF7DCD5), Color(0xFF8E2A17)),
  );

  static const dark = BotColors(
    glowA: BotTokens.peach,
    glowB: BotTokens.lilac,
    glowOpacity: 0.3,
    moneyIn: BotTokens.nightMoneyIn,
    ink3: BotTokens.nightInk3,
    frostedFill: Color(0x12FFFFFF), // white 7%
    frostedBorder: Color(0x1FFFFFFF), // white 12%
    tabBar: BotTokens.nightLine,
    tabIcon: Color(0xFFCFC6BA),
    sage: PillColors(Color(0xFF23382A), Color(0xFFBFE3C5)),
    lilac: PillColors(Color(0xFF3A2A44), Color(0xFFE5CCF0)),
    peach: PillColors(Color(0xFF45301F), Color(0xFFF7CFA8)),
    overdue: PillColors(Color(0xFF4A1D14), Color(0xFFF7C2B5)),
  );

  @override
  BotColors copyWith() => this;

  @override
  BotColors lerp(BotColors? other, double t) => t < 0.5 || other == null ? this : other;
}

extension BotTheme on BuildContext {
  BotColors get bot => Theme.of(this).extension<BotColors>() ?? BotColors.light;
}
