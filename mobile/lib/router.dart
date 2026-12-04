import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import 'screens/accounts_screens.dart';
import 'screens/auth_screens.dart';
import 'screens/documents_screen.dart';
import 'screens/kyc_screen.dart';
import 'screens/profile_screen.dart';
import 'screens/recipients_screen.dart';
import 'screens/settings_screen.dart';
import 'screens/statement_screen.dart';
import 'screens/transfer_screens.dart';
import 'state/providers.dart';

const _public = {'/welcome', '/register', '/sign-in'};

/// The app's routes. Signed out, only the welcome screens; signed in, the
/// gate decides where the customer belongs.
final routerProvider = Provider<GoRouter>((ref) {
  final session = ref.watch(sessionProvider);
  final router = GoRouter(
    initialLocation: '/splash',
    refreshListenable: session,
    redirect: (context, state) {
      final path = state.matchedLocation;
      return switch (session.state) {
        SessionState.unknown => path == '/splash' ? null : '/splash',
        SessionState.signedOut => _public.contains(path) ? null : '/welcome',
        SessionState.signedIn => _public.contains(path) || path == '/splash' ? '/gate' : null,
      };
    },
    routes: [
      GoRoute(
        path: '/splash',
        builder: (_, _) => const Scaffold(body: Center(child: CircularProgressIndicator())),
      ),
      GoRoute(path: '/welcome', builder: (_, _) => const WelcomeScreen()),
      GoRoute(path: '/register', builder: (_, _) => const CredentialsScreen(signUp: true)),
      GoRoute(path: '/sign-in', builder: (_, _) => const CredentialsScreen(signUp: false)),
      GoRoute(path: '/gate', builder: (_, _) => const GateScreen()),
      GoRoute(path: '/profile', builder: (_, _) => const ProfileScreen()),
      GoRoute(path: '/documents', builder: (_, _) => const DocumentsScreen()),
      GoRoute(path: '/kyc', builder: (_, _) => const KycScreen()),
      GoRoute(path: '/home', builder: (_, _) => const HomeScreen()),
      GoRoute(path: '/settings', builder: (_, _) => const SettingsScreen()),
      GoRoute(path: '/accounts/open', builder: (_, _) => const OpenAccountScreen()),
      GoRoute(
        path: '/accounts/:id',
        builder: (_, state) => AccountScreen(accountId: state.pathParameters['id']!),
        routes: [
          GoRoute(
            path: 'statement',
            builder: (_, state) => StatementScreen(accountId: state.pathParameters['id']!),
          ),
        ],
      ),
      GoRoute(
        path: '/send',
        builder: (_, state) => SendMoneyScreen(
          fromAccountId: state.uri.queryParameters['from'],
          toAccountNumber: state.uri.queryParameters['to'],
        ),
      ),
      GoRoute(path: '/transfers', builder: (_, _) => const TransfersScreen()),
      GoRoute(path: '/recipients', builder: (_, _) => const RecipientsScreen()),
      GoRoute(path: '/recipients/add', builder: (_, _) => const AddRecipientScreen()),
    ],
  );
  ref.onDispose(router.dispose);
  return router;
});
