import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/money.dart';
import '../widgets/common.dart';

String productTypeName(AppLocalizations l, String type) => switch (type) {
  'savings' => l.productSavings,
  'current' => l.productCurrent,
  _ => type,
};

/// The customer's accounts and their balances.
class HomeScreen extends ConsumerWidget {
  const HomeScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final accounts = ref.watch(accountsProvider);
    final name = ref.watch(customerProvider).value?.details.firstName ?? '';
    return Scaffold(
      appBar: AppBar(
        title: Text(l.homeTitle),
        actions: [
          IconButton(
            key: const Key('settings'),
            icon: const Icon(Icons.settings_outlined),
            tooltip: l.settings,
            onPressed: () => context.push('/settings'),
          ),
        ],
      ),
      floatingActionButton: FloatingActionButton.extended(
        key: const Key('open-account'),
        onPressed: () => context.push('/accounts/open'),
        icon: const Icon(Icons.add),
        label: Text(l.openAccount),
      ),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(accountsProvider.future),
        child: AsyncView(
          value: accounts,
          onRetry: () => ref.invalidate(accountsProvider),
          data: (list) => FormWidth(
            child: ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 96),
              children: [
                if (name.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 12),
                    child: Text(l.hello(name), style: Theme.of(context).textTheme.headlineSmall),
                  ),
                if (list.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 48),
                    child: Text(l.noAccounts, textAlign: TextAlign.center),
                  ),
                if (list.isNotEmpty) const _QuickActions(),
                for (final a in list) AccountCard(account: a),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class AccountCard extends StatelessWidget {
  const AccountCard({super.key, required this.account});

  final Account account;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final balance = account.balance;
    final status = switch (account.status) {
      'frozen' => l.accountStatusFrozen,
      'closed' => l.accountStatusClosed,
      _ => null,
    };
    return Card(
      margin: const EdgeInsets.only(bottom: 12),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: () => context.push('/accounts/${account.id}'),
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(child: Text(account.product.name, style: theme.textTheme.titleMedium)),
                  if (status != null) Chip(label: Text(status), visualDensity: VisualDensity.compact),
                ],
              ),
              Text(account.accountNumber, style: theme.textTheme.bodyMedium?.copyWith(letterSpacing: 1.2)),
              const SizedBox(height: 12),
              Text(l.balance, style: theme.textTheme.labelMedium),
              Text(
                balance == null ? l.balanceUnknown : formatMoney(balance, account.currency),
                style: theme.textTheme.headlineSmall?.copyWith(
                  color: theme.colorScheme.primary,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Opens an account: the customer chooses a product.
class OpenAccountScreen extends ConsumerStatefulWidget {
  const OpenAccountScreen({super.key});

  @override
  ConsumerState<OpenAccountScreen> createState() => _OpenAccountScreenState();
}

class _OpenAccountScreenState extends ConsumerState<OpenAccountScreen> {
  String? _productId;
  bool _busy = false;

  Future<void> _open() async {
    final l = context.l10n;
    final messenger = ScaffoldMessenger.of(context);
    setState(() => _busy = true);
    try {
      final account = await ref.read(apiProvider).openAccount(_productId!);
      ref.invalidate(accountsProvider);
      messenger.showSnackBar(SnackBar(content: Text(l.accountOpened(account.accountNumber))));
      if (mounted) context.pushReplacement('/accounts/${account.id}');
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final products = ref.watch(productsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.openAccountTitle)),
      body: AsyncView(
        value: products,
        onRetry: () => ref.invalidate(productsProvider),
        data: (list) => FormWidth(
          child: ListView(
            padding: const EdgeInsets.all(16),
            children: [
              Text(l.openAccountIntro, style: theme.textTheme.bodyLarge),
              const SizedBox(height: 12),
              if (list.isEmpty) Text(l.noProducts),
              RadioGroup<String>(
                groupValue: _productId,
                onChanged: (id) => setState(() => _productId = id),
                child: Column(
                  children: [
                    for (final p in list)
                      Card(
                        margin: const EdgeInsets.only(bottom: 10),
                        shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(12),
                          side: BorderSide(
                            color: _productId == p.id ? theme.colorScheme.primary : theme.colorScheme.outlineVariant,
                            width: _productId == p.id ? 2 : 1,
                          ),
                        ),
                        child: RadioListTile<String>(
                          key: Key('product-${p.code}'),
                          value: p.id,
                          title: Text('${p.name} · ${p.currency}'),
                          subtitle: Text(
                            [
                              productTypeName(l, p.type),
                              if (p.minBalance > 0) l.minBalance(formatMoney(p.minBalance, p.currency)),
                              if (p.dailyWithdrawalLimit > 0)
                                l.dailyLimit(formatMoney(p.dailyWithdrawalLimit, p.currency)),
                              p.interestRateBps > 0 ? l.interestRate(formatRate(p.interestRateBps)) : l.noInterest,
                            ].join('\n'),
                          ),
                          isThreeLine: true,
                        ),
                      ),
                  ],
                ),
              ),
              const SizedBox(height: 16),
              BusyButton(
                key: const Key('open-this'),
                label: l.openThis,
                busy: _busy,
                onPressed: _productId == null ? null : _open,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// An account: its balance, and its history, a page at a time.
class AccountScreen extends ConsumerStatefulWidget {
  const AccountScreen({super.key, required this.accountId});

  final String accountId;

  @override
  ConsumerState<AccountScreen> createState() => _AccountScreenState();
}

class _AccountScreenState extends ConsumerState<AccountScreen> {
  static const pageSize = 20;

  final _entries = <Entry>[];
  String? _cursor;
  bool _done = false;
  bool _loading = false;
  Object? _error;
  final _scroll = ScrollController();

  @override
  void initState() {
    super.initState();
    _scroll.addListener(() {
      if (_scroll.position.extentAfter < 300) _loadMore();
    });
    _loadMore();
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  Future<void> _loadMore() async {
    if (_loading || _done) return;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final page = await ref.read(apiProvider).history(widget.accountId, cursor: _cursor, limit: pageSize);
      if (!mounted) return;
      setState(() {
        _entries.addAll(page.entries);
        _cursor = page.nextCursor;
        _done = page.nextCursor == null;
      });
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _reload() async {
    setState(() {
      _entries.clear();
      _cursor = null;
      _done = false;
    });
    ref.invalidate(accountProvider(widget.accountId));
    ref.invalidate(chargesProvider(widget.accountId));
    await _loadMore();
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final account = ref.watch(accountProvider(widget.accountId));
    final locale = Localizations.localeOf(context).toLanguageTag();
    final dateFormat = DateFormat.yMMMd(locale).add_Hm();
    return Scaffold(
      appBar: AppBar(title: Text(account.value?.product.name ?? l.accountTitle)),
      body: RefreshIndicator(
        onRefresh: _reload,
        child: FormWidth(
          child: CustomScrollView(
            controller: _scroll,
            physics: const AlwaysScrollableScrollPhysics(),
            slivers: [
              SliverToBoxAdapter(
                child: switch (account) {
                  AsyncData(value: final a) => _AccountHeader(account: a),
                  AsyncError(:final error) => ErrorPanel(
                    error: error,
                    onRetry: () => ref.invalidate(accountProvider(widget.accountId)),
                  ),
                  _ => const Padding(
                    padding: EdgeInsets.all(32),
                    child: Center(child: CircularProgressIndicator()),
                  ),
                },
              ),
              SliverToBoxAdapter(
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Row(
                    children: [
                      Expanded(
                        child: FilledButton.icon(
                          key: const Key('account-send'),
                          onPressed: () => context.push('/send?from=${widget.accountId}'),
                          icon: const Icon(Icons.send),
                          label: Text(l.sendMoney),
                        ),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: OutlinedButton.icon(
                          key: const Key('account-statement'),
                          onPressed: () => context.push('/accounts/${widget.accountId}/statement'),
                          icon: const Icon(Icons.receipt_long),
                          label: Text(l.statementTitle),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
              SliverToBoxAdapter(child: ChargesSection(accountId: widget.accountId)),
              SliverToBoxAdapter(
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(16, 16, 16, 4),
                  child: Text(l.history, style: theme.textTheme.titleMedium),
                ),
              ),
              if (_entries.isEmpty && _done)
                SliverToBoxAdapter(
                  child: Padding(
                    padding: const EdgeInsets.all(24),
                    child: Text(l.noHistory, textAlign: TextAlign.center),
                  ),
                ),
              SliverList.separated(
                itemCount: _entries.length,
                separatorBuilder: (_, _) => const Divider(height: 1, indent: 16, endIndent: 16),
                itemBuilder: (context, i) {
                  final e = _entries[i];
                  final color = e.isCredit ? theme.colorScheme.primary : theme.colorScheme.onSurface;
                  return ListTile(
                    leading: CircleAvatar(
                      backgroundColor: e.isCredit
                          ? theme.colorScheme.primaryContainer
                          : theme.colorScheme.surfaceContainerHighest,
                      child: Icon(e.isCredit ? Icons.south_west : Icons.north_east, size: 18, color: color),
                    ),
                    title: Text(e.description.isEmpty ? '—' : e.description),
                    subtitle: Text(dateFormat.format(e.at.toLocal())),
                    trailing: Text(
                      '${e.isCredit ? '+' : '−'}${formatMoney(e.amount, e.currency)}',
                      style: theme.textTheme.titleSmall?.copyWith(color: color),
                    ),
                  );
                },
              ),
              SliverToBoxAdapter(
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Center(
                    child: _error != null
                        ? ErrorPanel(error: _error!, onRetry: _loadMore)
                        : _loading
                        ? const CircularProgressIndicator()
                        : _done
                        ? const SizedBox.shrink()
                        : OutlinedButton(key: const Key('load-more'), onPressed: _loadMore, child: Text(l.loadMore)),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _AccountHeader extends StatelessWidget {
  const _AccountHeader({required this.account});

  final Account account;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final balance = account.balance;
    return Container(
      margin: const EdgeInsets.all(16),
      padding: const EdgeInsets.all(20),
      // The bank's own green, in light and dark alike, with white and gold on it.
      decoration: BoxDecoration(color: brandGreen, borderRadius: BorderRadius.circular(16)),
      child: DefaultTextStyle(
        style: TextStyle(color: Colors.white),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(l.balance, style: TextStyle(color: Colors.white70)),
            const SizedBox(height: 4),
            Text(
              balance == null ? l.balanceUnknown : formatMoney(balance, account.currency),
              key: const Key('balance'),
              style: theme.textTheme.headlineMedium?.copyWith(color: Colors.white, fontWeight: FontWeight.w700),
            ),
            const SizedBox(height: 16),
            Text(l.accountNumber, style: TextStyle(color: Colors.white70)),
            Text(account.accountNumber, style: const TextStyle(fontSize: 18, letterSpacing: 1.5)),
            const SizedBox(height: 8),
            Text(
              '${productTypeName(l, account.product.type)} · ${l.openedOn(DateFormat.yMMMd(locale).format(account.openedAt.toLocal()))}',
              style: const TextStyle(color: brandGold),
            ),
          ],
        ),
      ),
    );
  }
}

/// Shortcuts to the money screens, above the accounts.
class _QuickActions extends StatelessWidget {
  const _QuickActions();

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    Widget action(Key key, IconData icon, String label, String path) => Expanded(
      child: Card(
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          key: key,
          onTap: () => context.push(path),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 14, horizontal: 4),
            child: Column(
              children: [
                Icon(icon, color: Theme.of(context).colorScheme.primary),
                const SizedBox(height: 6),
                Text(label, textAlign: TextAlign.center, style: Theme.of(context).textTheme.labelMedium),
              ],
            ),
          ),
        ),
      ),
    );
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Row(
        children: [
          action(const Key('home-send'), Icons.send, l.sendMoney, '/send'),
          action(const Key('home-transfers'), Icons.swap_horiz, l.transfersTitle, '/transfers'),
          action(const Key('home-recipients'), Icons.people_outline, l.recipientsTitle, '/recipients'),
          action(const Key('home-loans'), Icons.savings_outlined, l.loansTitle, '/loans'),
        ],
      ),
    );
  }
}

/// The month-end charges of an account: interest earned, after the
/// withholding tax, and monthly fees.
class ChargesSection extends ConsumerWidget {
  const ChargesSection({super.key, required this.accountId});

  final String accountId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final account = ref.watch(accountProvider(accountId)).value;
    final charges = ref.watch(chargesProvider(accountId));
    final locale = Localizations.localeOf(context).toLanguageTag();
    final currency = account?.currency ?? 'TZS';
    String month(String period) {
      final d = DateTime.tryParse('$period-01');
      return d == null ? period : DateFormat.yMMMM(locale).format(d);
    }

    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 20, 16, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(l.interestAndFees, style: theme.textTheme.titleMedium),
          const SizedBox(height: 8),
          switch (charges) {
            AsyncData(value: final list) when list.isEmpty => Text(l.noCharges, style: theme.textTheme.bodyMedium),
            AsyncData(value: final list) => Card(
              margin: EdgeInsets.zero,
              child: Column(
                children: [
                  _InterestSummary(charges: list, currency: currency),
                  const Divider(height: 1),
                  for (final c in list)
                    ListTile(
                      key: Key('charge-${c.id}'),
                      dense: true,
                      title: Text(c.isInterest ? l.chargeInterest(month(c.period)) : l.chargeFee(month(c.period))),
                      subtitle: Text(
                        [
                          if (c.isInterest && c.tax > 0)
                            l.chargeInterestDetail(formatMoney(c.gross, currency), formatMoney(c.tax, currency)),
                          if (!c.isPosted) l.chargeUnpaid,
                        ].join(' · '),
                      ),
                      trailing: Text(
                        '${c.isInterest ? '+' : '−'}${formatMoney(c.net, currency)}',
                        style: theme.textTheme.titleSmall?.copyWith(
                          color: c.isInterest ? theme.colorScheme.primary : theme.colorScheme.onSurface,
                        ),
                      ),
                    ),
                ],
              ),
            ),
            AsyncError(:final error) => ErrorPanel(
              error: error,
              onRetry: () => ref.invalidate(chargesProvider(accountId)),
            ),
            _ => const Center(child: CircularProgressIndicator()),
          },
        ],
      ),
    );
  }
}

class _InterestSummary extends StatelessWidget {
  const _InterestSummary({required this.charges, required this.currency});

  final List<Charge> charges;
  final String currency;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final paid = charges.where((c) => c.isInterest && c.isPosted);
    final net = paid.fold(0, (sum, c) => sum + c.net);
    final tax = paid.fold(0, (sum, c) => sum + c.tax);
    return Padding(
      padding: const EdgeInsets.all(16),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(l.interestEarned, style: theme.textTheme.labelMedium),
                Text(
                  formatMoney(net, currency),
                  key: const Key('interest-net'),
                  style: theme.textTheme.titleLarge?.copyWith(color: theme.colorScheme.primary),
                ),
              ],
            ),
          ),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                Text(l.taxWithheld, style: theme.textTheme.labelMedium),
                Text(formatMoney(tax, currency), key: const Key('interest-tax'), style: theme.textTheme.titleMedium),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
