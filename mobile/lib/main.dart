import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'l10n/gen/app_localizations.dart';
import 'router.dart';
import 'state/providers.dart';
import 'theme.dart';

void main() {
  runApp(
    ProviderScope(
      // A failed request is shown with a retry button: no silent retries.
      retry: (_, _) => null,
      child: const KileleApp(),
    ),
  );
}

class KileleApp extends ConsumerStatefulWidget {
  const KileleApp({super.key});

  @override
  ConsumerState<KileleApp> createState() => _KileleAppState();
}

class _KileleAppState extends ConsumerState<KileleApp> {
  @override
  void initState() {
    super.initState();
    // What survived the last run: the language, and perhaps a session.
    Future.microtask(() async {
      await ref.read(localeProvider.notifier).load();
      await ref.read(themeModeProvider.notifier).load();
      await ref.read(sessionProvider).restore(ref.read(apiProvider));
    });
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp.router(
      onGenerateTitle: (context) => AppLocalizations.of(context).appName,
      debugShowCheckedModeBanner: false,
      theme: buildTheme(Brightness.light),
      darkTheme: buildTheme(Brightness.dark),
      themeMode: ref.watch(themeModeProvider),
      locale: ref.watch(localeProvider),
      supportedLocales: AppLocalizations.supportedLocales,
      localizationsDelegates: const [
        AppLocalizations.delegate,
        GlobalMaterialLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
      ],
      routerConfig: ref.watch(routerProvider),
    );
  }
}
