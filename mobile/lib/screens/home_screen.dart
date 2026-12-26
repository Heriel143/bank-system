import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/models.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/money.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import 'notifications_screen.dart';

/// Home: the chosen account's balance in the glow, what to do with it, the
/// next loan instalment, and the latest few entries.
class HomeScreen extends ConsumerStatefulWidget {
  const HomeScreen({super.key});

  @override
  ConsumerState<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends ConsumerState<HomeScreen> {
  bool _hidden = false;

  /// The bell checks for news every minute while Home is up; there are no
  /// push notifications.
  Timer? _poll;

  @override
  void initState() {
    super.initState();
    _poll = Timer.periodic(const Duration(seconds: 60), (_) => ref.invalidate(unreadNoticesProvider));
  }

  @override
  void dispose() {
    _poll?.cancel();
    super.dispose();
  }

  Future<void> _refresh() {
    ref.invalidate(unreadNoticesProvider);
    ref.invalidate(myLoansProvider);
    ref.invalidate(recentActivityProvider);
    return ref.refresh(accountsProvider.future);
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final accounts = ref.watch(accountsProvider);
    final customer = ref.watch(customerProvider).value;
    final first = customer?.details.firstName ?? '';
    final full = '${customer?.details.firstName ?? ''} ${customer?.details.lastName ?? ''}'.trim();
    return Scaffold(
      body: GlowBackground(
        child: SafeArea(
          bottom: false,
          child: RefreshIndicator(
            onRefresh: _refresh,
            child: AsyncView(
              value: accounts,
              onRetry: () => ref.invalidate(accountsProvider),
              data: (list) {
                final account = pickAccount(list, ref.watch(chosenAccountProvider));
                return FormWidth(
                  child: ListView(
                    physics: const AlwaysScrollableScrollPhysics(),
                    padding: const EdgeInsets.fromLTRB(20, 16, 20, 24),
                    children: [
                      Row(
                        children: [
                          if (full.isNotEmpty) ...[Initials(full), const SizedBox(width: 12)],
                          Expanded(
                            child: first.isEmpty
                                ? const SizedBox.shrink()
                                : Semantics(
                                    header: true,
                                    child: Text(l.hello(first), style: theme.textTheme.headlineSmall),
                                  ),
                          ),
                          const NotificationBell(),
                        ],
                      ),
                      const SizedBox(height: 22),
                      if (account == null)
                        EmptyState(
                          icon: Icons.account_balance_wallet_outlined,
                          title: l.noAccounts,
                          body: l.homeNoAccountBody,
                          action: l.openAccount,
                          actionKey: const Key('open-account'),
                          onAction: () => context.push('/accounts/open'),
                        )
                      else ...[
                        _BalanceCard(
                          account: account,
                          hidden: _hidden,
                          onHide: () => setState(() => _hidden = !_hidden),
                        ),
                        const _LoanStrip(),
                        const SizedBox(height: 20),
                        _RecentActivity(account: account),
                      ],
                    ],
                  ),
                );
              },
            ),
          ),
        ),
      ),
    );
  }
}

class _BalanceCard extends StatelessWidget {
  const _BalanceCard({required this.account, required this.hidden, required this.onHide});

  final Account account;
  final bool hidden;
  final VoidCallback onHide;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = theme.colorScheme;
    final balance = account.balance;
    final line = theme.textTheme.bodySmall?.copyWith(color: c.onSurfaceVariant);
    return FrostedCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Semantics(
                      button: true,
                      label: l.changeAccount('${account.product.name} ${account.accountNumber}'),
                      excludeSemantics: true,
                      child: InkWell(
                        key: const Key('home-account'),
                        onTap: () => context.push('/accounts'),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(vertical: 6),
                          child: Wrap(
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              Text(account.product.name, style: line),
                              Text(' · ', style: line),
                              Text(account.accountNumber, style: line),
                              Icon(Icons.expand_more, size: 16, color: c.onSurfaceVariant),
                            ],
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(height: 6),
                    KeyedSubtree(
                      key: const Key('balance'),
                      child: balance == null
                          ? Text(l.balanceUnknown, style: theme.textTheme.titleMedium)
                          : FittedBox(
                              fit: BoxFit.scaleDown,
                              alignment: Alignment.centerLeft,
                              child: BigAmount(balance, account.currency, hidden: hidden),
                            ),
                    ),
                  ],
                ),
              ),
              IconButton(
                key: const Key('hide-balance'),
                tooltip: hidden ? l.showBalance : l.hideBalance,
                style: IconButton.styleFrom(backgroundColor: c.onSurface.withValues(alpha: 0.06)),
                onPressed: onHide,
                icon: Icon(hidden ? Icons.visibility_off_outlined : Icons.visibility_outlined, size: 18),
              ),
            ],
          ),
          const SizedBox(height: 18),
          Row(
            children: [
              Expanded(
                child: ActionCircle(
                  key: const Key('home-send'),
                  icon: Icons.north_east,
                  label: l.actionSend,
                  primary: true,
                  onTap: () => context.push('/send?from=${account.id}'),
                ),
              ),
              Expanded(
                child: ActionCircle(
                  key: const Key('home-pay'),
                  icon: Icons.credit_card,
                  label: l.tabPay,
                  onTap: () => context.go('/pay'),
                ),
              ),
              Expanded(
                child: ActionCircle(
                  key: const Key('home-recipients'),
                  icon: Icons.people_outline,
                  label: l.actionRecipients,
                  onTap: () => context.push('/recipients'),
                ),
              ),
              Expanded(
                child: ActionCircle(
                  key: const Key('home-loans'),
                  icon: Icons.toll_outlined,
                  label: l.loansTitle,
                  onTap: () => context.go('/loans'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

/// The next instalment of the customer's active loan, if they have one.
class _LoanStrip extends ConsumerWidget {
  const _LoanStrip();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final loans = ref.watch(myLoansProvider).value;
    final loan = loans?.loans.where((x) => x.status == LoanStatus.active && x.nextDue != null).firstOrNull;
    if (loan == null) return const SizedBox.shrink();
    final l = context.l10n;
    final theme = Theme.of(context);
    final next = loan.nextDue!;
    final paid = (next.number - 1).clamp(0, loan.termMonths);
    final locale = Localizations.localeOf(context).toLanguageTag();
    return Padding(
      padding: const EdgeInsets.only(top: 16),
      child: SolidCard(
        key: const Key('home-loan'),
        onTap: () => context.push('/loans/${loan.id}'),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(l.nextInstalment(loan.product.name), style: theme.textTheme.bodySmall),
                      const SizedBox(height: 2),
                      Text.rich(
                        TextSpan(
                          text: formatMoney(next.owed, loan.currency),
                          style: theme.textTheme.titleMedium,
                          children: [
                            TextSpan(
                              text: ' ${l.onDate(DateFormat.MMMd(locale).format(next.dueDate))}',
                              style: theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
                StatusPill(
                  loan.inArrears ? l.instOverdue : l.instalmentsPaid(paid, loan.termMonths),
                  tone: loan.inArrears ? PillTone.overdue : PillTone.lilac,
                ),
              ],
            ),
            const SizedBox(height: 12),
            ClipRRect(
              borderRadius: BorderRadius.circular(3),
              child: LinearProgressIndicator(value: loan.termMonths == 0 ? 0 : paid / loan.termMonths, minHeight: 6),
            ),
          ],
        ),
      ),
    );
  }
}

class _RecentActivity extends ConsumerWidget {
  const _RecentActivity({required this.account});

  final Account account;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final recent = ref.watch(recentActivityProvider(account.id));
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Expanded(
              child: Semantics(header: true, child: Text(l.recentActivity, style: theme.textTheme.titleMedium)),
            ),
            TextButton(
              key: const Key('see-all'),
              onPressed: () => context.push('/accounts/${account.id}'),
              child: Text(l.seeAll),
            ),
          ],
        ),
        switch (recent) {
          AsyncData(value: final entries) when entries.isEmpty => Padding(
            padding: const EdgeInsets.symmetric(vertical: 12),
            child: Text(l.noActivityBody, style: theme.textTheme.bodySmall),
          ),
          AsyncData(value: final entries) => Column(children: [for (final e in entries) EntryTile(entry: e)]),
          AsyncError() => TextButton(
            onPressed: () => ref.invalidate(recentActivityProvider(account.id)),
            child: Text(l.retry),
          ),
          _ => const Padding(
            padding: EdgeInsets.all(16),
            child: Center(child: CircularProgressIndicator()),
          ),
        },
      ],
    );
  }
}

/// One entry of an account's history: money in is green and signed +.
class EntryTile extends StatelessWidget {
  const EntryTile({super.key, required this.entry});

  final Entry entry;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final credit = entry.direction == 'credit';
    final locale = Localizations.localeOf(context).toLanguageTag();
    final amount = moneyParts(entry.amount, entry.currency);
    return BotTile(
      leading: Container(
        width: 40,
        height: 40,
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: theme.cardTheme.color,
          borderRadius: BorderRadius.circular(BotTokens.radiusSm),
        ),
        child: Icon(credit ? Icons.south_west : Icons.north_east, size: 18),
      ),
      title: entry.description,
      subtitle: [
        if (entry.pending) context.l10n.entryPending,
        DateFormat.MMMd(locale).add_Hm().format(entry.at.toLocal()),
      ].join(' · '),
      trailing: Text(
        '${credit ? '+' : '−'}${amount.whole}${amount.fraction == '.00' ? '' : amount.fraction}',
        style: theme.textTheme.titleSmall?.copyWith(
          fontWeight: FontWeight.w600,
          color: credit ? context.bot.moneyIn : theme.colorScheme.onSurface,
        ),
      ),
    );
  }
}

/// My accounts: the total, each account, and which one Home shows.
class MyAccountsScreen extends ConsumerWidget {
  const MyAccountsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final accounts = ref.watch(accountsProvider);
    final chosen = ref.watch(chosenAccountProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.myAccounts)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (list) {
          final shown = pickAccount(list, chosen);
          final totals = <String, int>{};
          for (final a in list) {
            if (a.balance != null && a.status != 'closed') totals[a.currency] = (totals[a.currency] ?? 0) + a.balance!;
          }
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
              children: [
                for (final MapEntry(key: currency, value: total) in totals.entries)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 16),
                    child: FrostedCard(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(l.myAccountsTotal(currency), style: theme.textTheme.bodySmall),
                          const SizedBox(height: 6),
                          FittedBox(
                            fit: BoxFit.scaleDown,
                            alignment: Alignment.centerLeft,
                            child: BigAmount(total, currency, key: Key('total-$currency')),
                          ),
                        ],
                      ),
                    ),
                  ),
                for (final a in list)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 10),
                    child: SolidCard(
                      key: Key('account-${a.id}'),
                      padding: const EdgeInsets.fromLTRB(12, 6, 4, 6),
                      onTap: () {
                        ref.read(chosenAccountProvider.notifier).choose(a.id);
                        if (context.canPop()) context.pop();
                      },
                      child: Row(
                        children: [
                          Icon(
                            a.id == shown?.id ? Icons.radio_button_checked : Icons.radio_button_off,
                            semanticLabel: a.id == shown?.id ? l.showOnHome : null,
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Padding(
                              padding: const EdgeInsets.symmetric(vertical: 6),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(a.product.name, style: theme.textTheme.titleSmall),
                                  Text(a.accountNumber, style: theme.textTheme.bodySmall),
                                  const SizedBox(height: 4),
                                  Text(
                                    a.balance == null ? l.balanceUnknown : formatMoney(a.balance!, a.currency),
                                    style: theme.textTheme.titleMedium,
                                  ),
                                ],
                              ),
                            ),
                          ),
                          IconButton(
                            key: Key('details-${a.id}'),
                            tooltip: l.accountDetails,
                            icon: const Icon(Icons.chevron_right),
                            onPressed: () => context.push('/accounts/${a.id}'),
                          ),
                        ],
                      ),
                    ),
                  ),
                const SizedBox(height: 8),
                OutlinedButton.icon(
                  key: const Key('open-account'),
                  onPressed: () => context.push('/accounts/open'),
                  icon: const Icon(Icons.add),
                  label: Text(l.openAnother),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}
