import 'package:flutter/material.dart';

// The bank's colours: deep green, and gold.
const brandGreen = Color(0xFF0B6E4F);
const brandGold = Color(0xFFF2A900);

ThemeData buildTheme(Brightness brightness) {
  final scheme = ColorScheme.fromSeed(
    seedColor: brandGreen,
    brightness: brightness,
  ).copyWith(secondary: brandGold, onSecondary: Colors.black);
  return ThemeData(
    useMaterial3: true,
    colorScheme: brightness == Brightness.light ? scheme.copyWith(primary: brandGreen) : scheme,
    inputDecorationTheme: const InputDecorationTheme(border: OutlineInputBorder()),
  );
}
