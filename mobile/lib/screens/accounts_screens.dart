import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../util/money.dart';
import '../widgets/common.dart';
import 'home_screen.dart';
import '../widgets/bot/bot.dart';

String productTypeName(AppLocalizations l, String type) => switch (type) {
  'savings' => l.productSavings,
  'current' => l.productCurrent,
  _ => type,
};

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
      ref.invalidate(recentActivityProvider);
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
                  padding: const EdgeInsets.symmetric(horizontal: 20),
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
                  padding: const EdgeInsets.fromLTRB(20, 20, 20, 4),
                  child: Semantics(header: true, child: Text(l.history, style: theme.textTheme.titleMedium)),
                ),
              ),
              if (_entries.isEmpty && _done)
                SliverToBoxAdapter(
                  child: Padding(
                    padding: const EdgeInsets.all(24),
                    child: Text(l.noHistory, textAlign: TextAlign.center),
                  ),
                ),
              SliverPadding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                sliver: SliverList.builder(
                  itemCount: _entries.length,
                  itemBuilder: (context, i) => EntryTile(entry: _entries[i]),
                ),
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
    final line = theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant);
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 8, 20, 16),
      child: FrostedCard(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '${productTypeName(l, account.product.type)} · ${l.openedOn(DateFormat.yMMMd(locale).format(account.openedAt.toLocal()))}',
              style: line,
            ),
            const SizedBox(height: 6),
            KeyedSubtree(
              key: const Key('balance'),
              child: balance == null
                  ? Text(l.balanceUnknown, style: theme.textTheme.titleMedium)
                  : FittedBox(
                      fit: BoxFit.scaleDown,
                      alignment: Alignment.centerLeft,
                      child: BigAmount(balance, account.currency),
                    ),
            ),
            const SizedBox(height: 10),
            Text(l.accountNumber, style: line),
            SelectableText(account.accountNumber, style: theme.textTheme.titleMedium?.copyWith(letterSpacing: 1.2)),
          ],
        ),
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
