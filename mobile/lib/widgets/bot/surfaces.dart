import 'dart:ui';

import 'package:flutter/material.dart';

import '../../theme.dart';

/// The peach and lilac blur behind the one figure that matters on a screen,
/// over the sand ground. Home, loan detail, Done and Welcome only.
class GlowBackground extends StatelessWidget {
  const GlowBackground({super.key, required this.child, this.height = 300});

  final Widget child;

  /// How far down the glow reaches.
  final double height;

  @override
  Widget build(BuildContext context) {
    final bot = context.bot;
    Widget blob(Color color, double w, double h) => ImageFiltered(
      imageFilter: ImageFilter.blur(sigmaX: 70, sigmaY: 70, tileMode: TileMode.decal),
      child: Container(
        width: w,
        height: h,
        decoration: BoxDecoration(
          color: color.withValues(alpha: bot.glowOpacity),
          shape: BoxShape.circle,
        ),
      ),
    );
    return ColoredBox(
      color: Theme.of(context).colorScheme.surface,
      child: Stack(
        children: [
          Positioned(
            top: height * 0.1,
            left: -70,
            child: ExcludeSemantics(child: blob(bot.glowA, 300, height * 0.85)),
          ),
          Positioned(top: 0, right: -80, child: ExcludeSemantics(child: blob(bot.glowB, 290, height * 0.8))),
          Positioned.fill(child: _OnGlow(child: child)),
        ],
      ),
    );
  }
}

/// Marks what lies over a [GlowBackground]: there, a [FrostedCard] blurs.
class _OnGlow extends InheritedWidget {
  const _OnGlow({required super.child});

  static bool of(BuildContext context) => context.dependOnInheritedWidgetOfExactType<_OnGlow>() != null;

  @override
  bool updateShouldNotify(_OnGlow oldWidget) => false;
}

/// White at 55% over a 24px blur, radius 28: the card over the glow. Away
/// from a glow there's nothing worth blurring, and a blur would only smear
/// nearby dark things (a chip, a heading) into the card: the same tint,
/// without the blur.
class FrostedCard extends StatelessWidget {
  const FrostedCard({super.key, required this.child, this.padding = const EdgeInsets.all(22)});

  final Widget child;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final bot = context.bot;
    final radius = BorderRadius.circular(BotTokens.radiusLg);
    final card = DecoratedBox(
      decoration: BoxDecoration(
        color: bot.frostedFill,
        borderRadius: radius,
        border: Border.all(color: bot.frostedBorder),
      ),
      child: Padding(padding: padding, child: child),
    );
    if (!_OnGlow.of(context)) return card;
    return ClipRRect(
      borderRadius: radius,
      child: BackdropFilter(filter: ImageFilter.blur(sigmaX: 24, sigmaY: 24), child: card),
    );
  }
}

/// White, radius 20: lists and rows.
class SolidCard extends StatelessWidget {
  const SolidCard({super.key, required this.child, this.padding = const EdgeInsets.all(16), this.onTap});

  final Widget child;
  final EdgeInsetsGeometry padding;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final radius = BorderRadius.circular(BotTokens.radiusMd);
    return Material(
      color: Theme.of(context).cardTheme.color,
      borderRadius: radius,
      child: InkWell(
        borderRadius: radius,
        onTap: onTap,
        child: Padding(padding: padding, child: child),
      ),
    );
  }
}
