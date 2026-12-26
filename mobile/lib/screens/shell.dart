import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../state/providers.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import 'statement_screen.dart';

/// The signed-in app: five tabs, each keeping its place, over the dark tab
/// bar. Detail screens open over all of it, without the bar.
class AppShell extends StatelessWidget {
  const AppShell({super.key, required this.shell});

  final StatefulNavigationShell shell;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return Scaffold(
      body: shell,
      // Under the content, not over it: nothing hides behind the bar.
      bottomNavigationBar: SafeArea(
        top: false,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 8, 20, 16),
          // As wide as a form, and only as tall as the bar.
          child: Center(
            heightFactor: 1,
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 560),
              child: BotTabBar(
                current: shell.currentIndex,
                onTap: (i) => shell.goBranch(i, initialLocation: i == shell.currentIndex),
                tabs: [
                  BotTab(Icons.home_outlined, l.tabHome, key: const Key('tab-home')),
                  BotTab(Icons.credit_card, l.tabPay, key: const Key('tab-pay')),
                  BotTab(Icons.toll_outlined, l.tabLoans, key: const Key('tab-loans')),
                  BotTab(Icons.description_outlined, l.tabStatement, key: const Key('tab-statement')),
                  BotTab(Icons.person_outline, l.tabProfile, key: const Key('tab-profile')),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// The Statement tab: the chosen account's statement.
class StatementTab extends ConsumerWidget {
  const StatementTab({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final accounts = ref.watch(accountsProvider);
    return AsyncView(
      value: accounts,
      onRetry: () => ref.invalidate(accountsProvider),
      data: (list) {
        if (list.isEmpty) {
          return Scaffold(
            body: EmptyState(
              icon: Icons.description_outlined,
              title: l.tabStatement,
              body: l.statementNoAccount,
              action: l.openAccount,
              onAction: () => context.push('/accounts/open'),
            ),
          );
        }
        final chosen = ref.watch(chosenAccountProvider);
        final account = list.firstWhere((a) => a.id == chosen, orElse: () => list.first);
        return StatementScreen(key: ValueKey(account.id), accountId: account.id, asTab: true);
      },
    );
  }
}
