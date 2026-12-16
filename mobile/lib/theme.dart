import 'package:flutter/material.dart';

import 'theme/tokens.dart';

export 'theme/tokens.dart';

/// Credits, and things that went well. Kept for the screens still to move to
/// [BotColors]: prefer `context.bot.moneyIn`.
const brandGreen = BotTokens.moneyIn;

/// Waiting. Prefer `context.bot.peach`.
const brandGold = BotTokens.ember;

ColorScheme _scheme(Brightness b) => b == Brightness.light
    ? const ColorScheme(
        brightness: Brightness.light,
        primary: BotTokens.ink,
        onPrimary: BotTokens.sand,
        primaryContainer: BotTokens.line,
        onPrimaryContainer: BotTokens.ink,
        secondary: BotTokens.ink2,
        onSecondary: BotTokens.paper,
        secondaryContainer: Color(0xFFEFE3F4),
        onSecondaryContainer: Color(0xFF5B2D6B),
        tertiary: Color(0xFF7A3B12),
        onTertiary: BotTokens.paper,
        tertiaryContainer: Color(0xFFFBE7D8),
        onTertiaryContainer: Color(0xFF7A3B12),
        error: Color(0xFF8E2A17),
        onError: BotTokens.paper,
        errorContainer: Color(0xFFF7DCD5),
        onErrorContainer: Color(0xFF8E2A17),
        surface: BotTokens.sand,
        onSurface: BotTokens.ink,
        onSurfaceVariant: BotTokens.ink2,
        surfaceContainerLowest: BotTokens.paper,
        surfaceContainerLow: BotTokens.paper,
        surfaceContainer: BotTokens.paper,
        surfaceContainerHigh: Color(0xFFF8F4EE),
        surfaceContainerHighest: BotTokens.line,
        outline: Color(0xFFCFC6BA),
        outlineVariant: BotTokens.line,
        inverseSurface: BotTokens.ink,
        onInverseSurface: BotTokens.sand,
        inversePrimary: BotTokens.sand,
        shadow: Colors.black,
        scrim: Colors.black,
      )
    : const ColorScheme(
        brightness: Brightness.dark,
        primary: BotTokens.sand,
        onPrimary: BotTokens.ink,
        primaryContainer: BotTokens.nightLine,
        onPrimaryContainer: BotTokens.sand,
        secondary: BotTokens.nightInk2,
        onSecondary: BotTokens.ink,
        secondaryContainer: Color(0xFF3A2A44),
        onSecondaryContainer: Color(0xFFE5CCF0),
        tertiary: Color(0xFFF7CFA8),
        onTertiary: BotTokens.ink,
        tertiaryContainer: Color(0xFF45301F),
        onTertiaryContainer: Color(0xFFF7CFA8),
        error: Color(0xFFF7A08C),
        onError: BotTokens.ink,
        errorContainer: Color(0xFF4A1D14),
        onErrorContainer: Color(0xFFF7C2B5),
        surface: BotTokens.night,
        onSurface: BotTokens.sand,
        onSurfaceVariant: BotTokens.nightInk2,
        surfaceContainerLowest: BotTokens.night,
        surfaceContainerLow: BotTokens.nightPaper,
        surfaceContainer: BotTokens.nightPaper,
        surfaceContainerHigh: Color(0xFF26211C),
        surfaceContainerHighest: BotTokens.nightLine,
        outline: Color(0xFF5E554C),
        outlineVariant: BotTokens.nightLine,
        inverseSurface: BotTokens.sand,
        onInverseSurface: BotTokens.ink,
        inversePrimary: BotTokens.ink,
        shadow: Colors.black,
        scrim: Colors.black,
      );

TextStyle _t(double size, FontWeight weight, {double tracking = 0, double? height}) => TextStyle(
  fontFamily: BotTokens.font,
  fontSize: size,
  fontWeight: weight,
  letterSpacing: size * tracking,
  height: height,
);

/// The System board's type: big figures light, titles semi-bold, tightened.
TextTheme _text(ColorScheme c) => TextTheme(
  displayLarge: _t(52, FontWeight.w300, tracking: -0.03, height: 1),
  displayMedium: _t(42, FontWeight.w300, tracking: -0.03, height: 1),
  displaySmall: _t(34, FontWeight.w300, tracking: -0.03, height: 1.1),
  headlineLarge: _t(32, FontWeight.w600, tracking: -0.02),
  headlineMedium: _t(28, FontWeight.w600, tracking: -0.02),
  headlineSmall: _t(24, FontWeight.w600, tracking: -0.02),
  titleLarge: _t(20, FontWeight.w600, tracking: -0.01),
  titleMedium: _t(17, FontWeight.w600),
  titleSmall: _t(15, FontWeight.w500),
  bodyLarge: _t(16, FontWeight.w400, height: 1.45),
  bodyMedium: _t(15, FontWeight.w400, height: 1.45),
  bodySmall: _t(13, FontWeight.w400, height: 1.4).copyWith(color: c.onSurfaceVariant),
  labelLarge: _t(15, FontWeight.w600),
  labelMedium: _t(13, FontWeight.w600),
  labelSmall: _t(12, FontWeight.w600, tracking: 0.01),
).apply(bodyColor: c.onSurface, displayColor: c.onSurface);

ThemeData buildTheme(Brightness brightness) {
  final c = _scheme(brightness);
  final text = _text(c);
  final light = brightness == Brightness.light;
  final paper = light ? BotTokens.paper : BotTokens.nightPaper;
  const pill = StadiumBorder();
  const buttonSize = Size(64, BotTokens.buttonHeight);
  const buttonPadding = EdgeInsets.symmetric(horizontal: 24);
  OutlineInputBorder field(Color color, [double width = 1]) => OutlineInputBorder(
    borderRadius: BorderRadius.circular(BotTokens.radiusSm),
    borderSide: BorderSide(color: color, width: width),
  );

  return ThemeData(
    useMaterial3: true,
    brightness: brightness,
    colorScheme: c,
    fontFamily: BotTokens.font,
    textTheme: text,
    scaffoldBackgroundColor: c.surface,
    canvasColor: c.surface,
    dividerColor: c.outlineVariant,
    extensions: [light ? BotColors.light : BotColors.dark],
    appBarTheme: AppBarTheme(
      backgroundColor: c.surface,
      foregroundColor: c.onSurface,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      scrolledUnderElevation: 0,
      centerTitle: false,
      titleTextStyle: text.titleLarge,
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: c.primary,
        foregroundColor: c.onPrimary,
        minimumSize: buttonSize,
        padding: buttonPadding,
        shape: pill,
        textStyle: text.labelLarge,
      ),
    ),
    elevatedButtonTheme: ElevatedButtonThemeData(
      style: ElevatedButton.styleFrom(
        backgroundColor: c.primary,
        foregroundColor: c.onPrimary,
        elevation: 0,
        minimumSize: buttonSize,
        padding: buttonPadding,
        shape: pill,
        textStyle: text.labelLarge,
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: c.onSurface,
        side: BorderSide(color: c.onSurface, width: 1.5),
        minimumSize: buttonSize,
        padding: buttonPadding,
        shape: pill,
        textStyle: text.labelLarge,
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        foregroundColor: c.onSurface,
        minimumSize: const Size(44, 44),
        shape: pill,
        textStyle: text.labelLarge,
      ),
    ),
    iconButtonTheme: IconButtonThemeData(
      style: IconButton.styleFrom(foregroundColor: c.onSurface, minimumSize: const Size(44, 44)),
    ),
    floatingActionButtonTheme: FloatingActionButtonThemeData(
      backgroundColor: c.primary,
      foregroundColor: c.onPrimary,
      elevation: 0,
      shape: pill,
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: paper,
      contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 16),
      border: field(c.outlineVariant),
      enabledBorder: field(c.outlineVariant),
      focusedBorder: field(c.onSurface, 1.5),
      errorBorder: field(c.error),
      focusedErrorBorder: field(c.error, 1.5),
      labelStyle: text.bodyMedium?.copyWith(color: c.onSurfaceVariant),
      floatingLabelStyle: text.bodyMedium?.copyWith(color: c.onSurface),
      hintStyle: text.bodyMedium?.copyWith(color: c.onSurfaceVariant),
    ),
    cardTheme: CardThemeData(
      color: paper,
      surfaceTintColor: Colors.transparent,
      elevation: 0,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(BotTokens.radiusMd)),
    ),
    listTileTheme: ListTileThemeData(
      titleTextStyle: text.titleSmall,
      subtitleTextStyle: text.bodySmall,
      iconColor: c.onSurfaceVariant,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(BotTokens.radiusMd)),
    ),
    chipTheme: ChipThemeData(
      backgroundColor: paper,
      selectedColor: c.primary,
      secondarySelectedColor: c.primary,
      labelStyle: text.labelMedium?.copyWith(color: c.onSurface),
      secondaryLabelStyle: text.labelMedium?.copyWith(color: c.onPrimary),
      side: BorderSide(color: c.outlineVariant),
      shape: pill,
      showCheckmark: false,
    ),
    segmentedButtonTheme: SegmentedButtonThemeData(
      style: SegmentedButton.styleFrom(
        selectedBackgroundColor: c.primary,
        selectedForegroundColor: c.onPrimary,
        backgroundColor: paper,
        foregroundColor: c.onSurface,
        side: BorderSide(color: c.outlineVariant),
        textStyle: text.labelMedium,
      ),
    ),
    snackBarTheme: SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: c.inverseSurface,
      contentTextStyle: text.bodyMedium?.copyWith(color: c.onInverseSurface),
      actionTextColor: light ? BotTokens.peach : const Color(0xFF7A3B12),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(BotTokens.radiusSm)),
    ),
    bottomSheetTheme: BottomSheetThemeData(
      backgroundColor: c.surface,
      surfaceTintColor: Colors.transparent,
      showDragHandle: true,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(BotTokens.radiusLg)),
      ),
    ),
    dialogTheme: DialogThemeData(
      backgroundColor: c.surface,
      surfaceTintColor: Colors.transparent,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(BotTokens.radiusLg)),
      titleTextStyle: text.titleLarge,
    ),
    dividerTheme: DividerThemeData(color: c.outlineVariant, thickness: 1, space: 1),
    progressIndicatorTheme: ProgressIndicatorThemeData(
      color: c.onSurface,
      linearTrackColor: c.outlineVariant,
      circularTrackColor: Colors.transparent,
    ),
    sliderTheme: SliderThemeData(
      activeTrackColor: c.onSurface,
      inactiveTrackColor: c.outlineVariant,
      thumbColor: c.onSurface,
    ),
    switchTheme: SwitchThemeData(
      thumbColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? c.onPrimary : c.outline),
      trackColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? c.primary : paper),
    ),
  );
}
