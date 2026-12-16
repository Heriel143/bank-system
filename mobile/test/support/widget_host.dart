import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:kilele_bank/l10n/gen/app_localizations.dart';
import 'package:kilele_bank/theme.dart';

/// One widget alone, in the app's theme and language: for widget tests that
/// need no API and no router.
Widget host(Widget child, {Brightness brightness = Brightness.light, Locale locale = const Locale('en')}) {
  return MaterialApp(
    theme: buildTheme(brightness),
    locale: locale,
    supportedLocales: AppLocalizations.supportedLocales,
    localizationsDelegates: const [
      AppLocalizations.delegate,
      GlobalMaterialLocalizations.delegate,
      GlobalWidgetsLocalizations.delegate,
      GlobalCupertinoLocalizations.delegate,
    ],
    home: Scaffold(body: child),
  );
}
