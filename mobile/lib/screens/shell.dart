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

/// Every way to pay that works today. Bills, GePG and other banks come
/// later, and aren't shown until they do.
class PayScreen extends StatelessWidget {
  const PayScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    return Scaffold(
      body: SafeArea(
        child: FormWidth(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(20, 24, 20, 24),
            children: [
              Semantics(header: true, child: Text(l.payTitle, style: theme.textTheme.headlineMedium)),
              const SizedBox(height: 20),
              SolidCard(
                padding: const EdgeInsets.all(8),
                child: Column(
                  children: [
                    BotTile(
                      key: const Key('pay-send'),
                      icon: Icons.north_east,
                      title: l.payBotAccount,
                      subtitle: l.payBotAccountBody,
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => context.push('/send'),
                    ),
                    BotTile(
                      key: const Key('pay-recipients'),
                      icon: Icons.people_outline,
                      title: l.recipientsTitle,
                      subtitle: l.payRecipientsBody,
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => context.push('/recipients'),
                    ),
                    BotTile(
                      key: const Key('pay-transfers'),
                      icon: Icons.swap_horiz,
                      title: l.transfersTitle,
                      subtitle: l.payHistoryBody,
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => context.push('/transfers'),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 16),
              NoticeCard(text: l.payLater, icon: Icons.schedule, error: false),
            ],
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
