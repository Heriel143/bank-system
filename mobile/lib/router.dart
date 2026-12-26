import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import 'api/models.dart';
import 'screens/accounts_screens.dart';
import 'screens/auth_screens.dart';
import 'screens/login_screens.dart';
import 'screens/notifications_screen.dart';
import 'screens/pay_screens.dart';
import 'screens/security_screen.dart';
import 'screens/documents_screen.dart';
import 'screens/home_screen.dart';
import 'screens/kyc_screen.dart';
import 'screens/loan_detail_screens.dart';
import 'screens/loan_screens.dart';
import 'screens/profile_screen.dart';
import 'screens/recipients_screen.dart';
import 'screens/settings_screen.dart';
import 'screens/shell.dart';
import 'screens/statement_screen.dart';
import 'screens/support_screen.dart';
import 'screens/transfer_screens.dart';
import 'state/providers.dart';

/// Signed out on a phone BOT doesn't trust: welcome, opening an account, and
/// the phone check.
const _newPhone = {'/welcome', '/register', '/register/pin', '/phone', '/phone/code', '/phone/pin'};

/// Signed out on a trusted phone: the PIN, or the phone check after
/// forgetting it.
const _trustedPhone = {'/pin', '/phone', '/phone/code', '/phone/pin'};

/// The app's routes. Signed out, the PIN on a trusted phone, or the welcome
/// screens; signed in, the gate decides where the customer belongs.
final routerProvider = Provider<GoRouter>((ref) {
  final session = ref.watch(sessionProvider);
  final router = GoRouter(
    initialLocation: '/splash',
    refreshListenable: session,
    redirect: (context, state) {
      final path = state.matchedLocation;
      return switch (session.state) {
        SessionState.unknown => path == '/splash' ? null : '/splash',
        SessionState.signedOut when session.device != null => _trustedPhone.contains(path) ? null : '/pin',
        SessionState.signedOut => _newPhone.contains(path) ? null : '/welcome',
        SessionState.signedIn =>
          _newPhone.contains(path) || _trustedPhone.contains(path) || path == '/splash' ? '/gate' : null,
      };
    },
    routes: [
      GoRoute(
        path: '/splash',
        builder: (_, _) => const Scaffold(body: Center(child: CircularProgressIndicator())),
      ),
      GoRoute(path: '/welcome', builder: (_, _) => const WelcomeScreen()),
      GoRoute(path: '/register', builder: (_, _) => const RegisterScreen()),
      GoRoute(
        path: '/register/pin',
        builder: (_, state) => switch (state.extra) {
          final String email => CreatePinScreen(email: email),
          _ => const RegisterScreen(),
        },
      ),
      GoRoute(
        path: '/phone',
        builder: (_, state) => PhoneCheckScreen(
          purpose: state.uri.queryParameters['purpose'] == 'reset_pin'
              ? PhonePurpose.resetPin
              : PhonePurpose.trustPhone,
          again: state.uri.queryParameters['again'] == '1',
        ),
      ),
      // Carried from step to step; after a reload, start the check again.
      GoRoute(
        path: '/phone/code',
        builder: (_, state) => switch (state.extra) {
          final PhoneFlow flow => PhoneCodeScreen(flow: flow),
          _ => const PhoneCheckScreen(),
        },
      ),
      GoRoute(
        path: '/phone/pin',
        builder: (_, state) => switch (state.extra) {
          final PhoneFlow flow when flow.token != null => PhonePinScreen(flow: flow),
          _ => const PhoneCheckScreen(),
        },
      ),
      GoRoute(path: '/pin', builder: (_, _) => const PinLoginScreen()),
      GoRoute(path: '/gate', builder: (_, _) => const GateScreen()),
      // Signed in: five tabs, each its own stack, under one bar.
      StatefulShellRoute.indexedStack(
        builder: (_, _, shell) => AppShell(shell: shell),
        branches: [
          StatefulShellBranch(
            routes: [GoRoute(path: '/home', builder: (_, _) => const HomeScreen())],
          ),
          StatefulShellBranch(
            routes: [GoRoute(path: '/pay', builder: (_, _) => const PayScreen())],
          ),
          StatefulShellBranch(
            routes: [GoRoute(path: '/loans', builder: (_, _) => const LoansScreen())],
          ),
          StatefulShellBranch(
            routes: [GoRoute(path: '/statement', builder: (_, _) => const StatementTab())],
          ),
          StatefulShellBranch(
            routes: [GoRoute(path: '/profile', builder: (_, _) => const SettingsScreen())],
          ),
        ],
      ),
      // The KYC form: before there are tabs, and from Profile after.
      GoRoute(path: '/profile/details', builder: (_, _) => const ProfileScreen()),
      GoRoute(path: '/documents', builder: (_, _) => const DocumentsScreen()),
      GoRoute(path: '/kyc', builder: (_, _) => const KycScreen()),
      GoRoute(path: '/settings', redirect: (_, _) => '/profile'),
      GoRoute(path: '/notifications', builder: (_, _) => const NotificationsScreen()),
      GoRoute(path: '/support', builder: (_, _) => const SupportScreen()),
      GoRoute(path: '/security', builder: (_, _) => const SecurityScreen()),
      GoRoute(path: '/accounts', builder: (_, _) => const MyAccountsScreen()),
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
      GoRoute(
        path: '/pay/tips',
        builder: (_, state) => TipsScreen(toBank: state.uri.queryParameters['to'] == 'bank'),
      ),
      GoRoute(
        path: '/pay/gepg',
        builder: (_, state) => GepgScreen(controlNumber: state.uri.queryParameters['control']),
      ),
      GoRoute(
        path: '/pay/bills/:category',
        builder: (_, state) => BillersScreen(category: state.pathParameters['category']!),
      ),
      GoRoute(
        path: '/pay/bill/:code',
        builder: (_, state) => BillPayScreen(
          code: state.pathParameters['code']!,
          reference: state.uri.queryParameters['ref'],
          amount: int.tryParse(state.uri.queryParameters['amount'] ?? ''),
        ),
      ),
      GoRoute(path: '/payments', builder: (_, _) => const PaymentsScreen()),
      GoRoute(
        path: '/payments/:id',
        builder: (_, state) => PaymentReceiptScreen(id: state.pathParameters['id']!),
      ),
      GoRoute(path: '/withdraw', builder: (_, _) => const WithdrawScreen()),
      GoRoute(path: '/agents', builder: (_, _) => const AgentsScreen()),
      GoRoute(path: '/scan', builder: (_, _) => const ScanScreen()),
      GoRoute(
        path: '/cards',
        builder: (_, state) => CardsScreen(cardId: state.uri.queryParameters['card']),
      ),
      GoRoute(
        path: '/cards/new',
        builder: (_, state) =>
            NewCardScreen(kind: state.uri.queryParameters['kind'] == 'physical' ? CardKind.physical : CardKind.virtual),
      ),
      GoRoute(
        path: '/cards/:id/activate',
        builder: (_, state) => CardPinScreen(id: state.pathParameters['id']!, activate: true),
      ),
      GoRoute(
        path: '/cards/:id/pin',
        builder: (_, state) => CardPinScreen(id: state.pathParameters['id']!),
      ),
      GoRoute(path: '/requests', builder: (_, _) => const RequestsScreen()),
      GoRoute(path: '/requests/new', builder: (_, _) => const NewRequestScreen()),
      GoRoute(
        path: '/requests/:id',
        builder: (_, state) => RequestScreen(id: state.pathParameters['id']!),
      ),
      GoRoute(path: '/standing-orders', builder: (_, _) => const StandingOrdersScreen()),
      GoRoute(path: '/standing-orders/new', builder: (_, _) => const NewStandingOrderScreen()),
      GoRoute(
        path: '/standing-orders/:id',
        builder: (_, state) => StandingOrderScreen(id: state.pathParameters['id']!),
      ),
      GoRoute(
        path: '/limits',
        builder: (_, state) => LimitsScreen(accountId: state.uri.queryParameters['account']),
      ),
      GoRoute(path: '/recipients', builder: (_, _) => const RecipientsScreen()),
      GoRoute(path: '/recipients/add', builder: (_, _) => const AddRecipientScreen()),
      GoRoute(
        path: '/loans/new',
        builder: (_, state) => LoanCalculatorScreen(productId: state.uri.queryParameters['product']),
      ),
      GoRoute(
        path: '/loans/apply',
        builder: (_, state) {
          final q = state.uri.queryParameters;
          final amount = int.tryParse(q['amount'] ?? '');
          final term = int.tryParse(q['term'] ?? '');
          final product = q['product'];
          // Without a quote to apply for, start at the calculator.
          if (product == null || amount == null || term == null) return const LoanCalculatorScreen();
          return LoanApplyScreen(productId: product, amount: amount, term: term);
        },
      ),
      GoRoute(
        path: '/loans/applications/:id',
        builder: (_, state) => LoanApplicationScreen(applicationId: state.pathParameters['id']!),
      ),
      GoRoute(
        path: '/loans/:id',
        builder: (_, state) => LoanScreen(loanId: state.pathParameters['id']!),
        routes: [
          GoRoute(
            path: 'repay',
            builder: (_, state) => RepayLoanScreen(
              loanId: state.pathParameters['id']!,
              payoff: state.uri.queryParameters['payoff'] == '1',
              overdue: state.uri.queryParameters['overdue'] == '1',
            ),
          ),
        ],
      ),
    ],
  );
  ref.onDispose(router.dispose);
  return router;
});
