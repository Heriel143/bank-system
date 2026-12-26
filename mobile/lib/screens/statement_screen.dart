import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/money.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';

/// YYYY-MM for a month.
String monthKey(DateTime d) => '${d.year.toString().padLeft(4, '0')}-${d.month.toString().padLeft(2, '0')}';

/// The months an account has statements for, newest first: from the month
/// it opened to [now]'s.
List<String> statementMonths(DateTime openedAt, DateTime now) {
  final out = <String>[];
  var m = DateTime(now.year, now.month);
  final first = DateTime(openedAt.year, openedAt.month);
  while (!m.isBefore(first) && out.length < 120) {
    out.add(monthKey(m));
    m = DateTime(m.year, m.month - 1);
  }
  return out;
}

/// An account's statement for a month: on screen, and as a PDF to keep.
class StatementScreen extends ConsumerStatefulWidget {
  const StatementScreen({super.key, required this.accountId, this.now, this.asTab = false});

  final String accountId;

  /// Shown as the Statement tab, not pushed from an account.
  final bool asTab;

  /// Today, for tests.
  final DateTime? now;

  @override
  ConsumerState<StatementScreen> createState() => _StatementScreenState();
}

class _StatementScreenState extends ConsumerState<StatementScreen> {
  String? _month;
  bool _downloading = false;

  Future<void> _download(Account account, String month) async {
    final l = context.l10n;
    final messenger = ScaffoldMessenger.of(context);
    setState(() => _downloading = true);
    try {
      final file = await ref.read(apiProvider).statementPdf(account.id, month);
      await ref
          .read(fileSaverProvider)
          .save(
            DownloadedFile(
              bytes: file.bytes,
              filename: 'statement-${account.accountNumber}-$month.pdf',
              contentType: file.contentType,
            ),
          );
      messenger.showSnackBar(SnackBar(content: Text(l.statementDownloaded)));
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _downloading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final account = ref.watch(accountProvider(widget.accountId));
    final locale = Localizations.localeOf(context).toLanguageTag();
    return Scaffold(
      appBar: AppBar(title: Text(l.statementTitle), automaticallyImplyLeading: !widget.asTab),
      body: AsyncView(
        value: account,
        onRetry: () => ref.invalidate(accountProvider(widget.accountId)),
        data: (a) {
          final months = statementMonths(a.openedAt.toLocal(), widget.now ?? DateTime.now());
          final month = _month ?? months.first;
          final statement = ref.watch(statementProvider((accountId: a.id, month: month)));
          final line = theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant);
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
              children: [
                Semantics(
                  button: widget.asTab,
                  label: widget.asTab ? l.changeAccount('${a.product.name} ${a.accountNumber}') : null,
                  excludeSemantics: widget.asTab,
                  child: InkWell(
                    key: const Key('statement-account'),
                    onTap: widget.asTab ? () => context.push('/accounts') : null,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(vertical: 6),
                      child: Wrap(
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          Text(a.product.name, style: line),
                          Text(' · ', style: line),
                          Text(a.accountNumber, style: line),
                          if (widget.asTab)
                            Icon(Icons.expand_more, size: 16, color: theme.colorScheme.onSurfaceVariant),
                        ],
                      ),
                    ),
                  ),
                ),
                const SizedBox(height: 8),
                SizedBox(
                  height: 40,
                  child: ListView.separated(
                    key: const Key('statement-month'),
                    scrollDirection: Axis.horizontal,
                    itemCount: months.length,
                    separatorBuilder: (_, _) => const SizedBox(width: 8),
                    itemBuilder: (context, i) {
                      final m = months[i];
                      final date = DateTime.parse('$m-01');
                      final sameYear = date.year == (widget.now ?? DateTime.now()).year;
                      return ChoiceChip(
                        key: Key('month-$m'),
                        label: Text((sameYear ? DateFormat.MMMM(locale) : DateFormat.yMMM(locale)).format(date)),
                        selected: m == month,
                        onSelected: (_) => setState(() => _month = m),
                      );
                    },
                  ),
                ),
                const SizedBox(height: 16),
                AsyncView(
                  value: statement,
                  onRetry: () => ref.invalidate(statementProvider((accountId: a.id, month: month))),
                  data: (s) => _StatementBody(statement: s),
                ),
                const SizedBox(height: 16),
                OutlinedButton.icon(
                  key: const Key('download-pdf'),
                  onPressed: _downloading ? null : () => _download(a, month),
                  icon: _downloading
                      ? const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2))
                      : const Icon(Icons.download),
                  label: Text(l.downloadPdf),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}

class _StatementBody extends StatelessWidget {
  const _StatementBody({required this.statement});

  final Statement statement;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final s = statement;
    final c = s.currency;
    final locale = Localizations.localeOf(context).toLanguageTag();
    Widget row(String label, int amount, {Key? key, bool strong = false, Color? color}) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        children: [
          Expanded(child: Text(label, style: theme.textTheme.bodyMedium)),
          Text(
            formatMoney(amount, c),
            key: key,
            style: (strong ? theme.textTheme.titleMedium : theme.textTheme.bodyMedium)?.copyWith(
              color: color,
              fontWeight: strong ? FontWeight.w600 : null,
            ),
          ),
        ],
      ),
    );

    // The lines, newest day first, grouped by day.
    final days = <DateTime, List<StatementLine>>{};
    for (final line in s.lines.reversed) {
      final at = line.at.toLocal();
      (days[DateTime(at.year, at.month, at.day)] ??= []).add(line);
    }
    final now = DateTime.now();
    final today = DateTime(now.year, now.month, now.day);
    String dayLabel(DateTime d) => d == today
        ? l.today
        : d == today.subtract(const Duration(days: 1))
        ? l.yesterday
        : DateFormat.MMMEd(locale).format(d);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        FrostedCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(l.closingBalance, style: theme.textTheme.bodySmall),
              const SizedBox(height: 4),
              FittedBox(
                fit: BoxFit.scaleDown,
                alignment: Alignment.centerLeft,
                child: BigAmount(s.closing, c, size: 40, key: const Key('closing')),
              ),
              const SizedBox(height: 12),
              row(l.openingBalance, s.opening, key: const Key('opening')),
              row(l.moneyIn, s.moneyIn, key: const Key('money-in'), color: context.bot.moneyIn),
              row(l.moneyOut, s.moneyOut, key: const Key('money-out')),
            ],
          ),
        ),
        if (s.truncated)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 8),
            child: NoticeCard(text: l.statementTruncated),
          ),
        const SizedBox(height: 12),
        if (s.lines.isEmpty)
          EmptyState(icon: Icons.receipt_long_outlined, title: l.noActivity, body: l.noStatementLines)
        else
          for (final MapEntry(key: day, value: lines) in days.entries) ...[
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 12, 4, 4),
              child: Semantics(
                header: true,
                child: Text(
                  dayLabel(day),
                  style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                ),
              ),
            ),
            SolidCard(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
              child: Column(
                children: [
                  for (final line in lines)
                    BotTile(
                      title: line.description.isEmpty ? '—' : line.description,
                      subtitle: DateFormat.Hm(locale).format(line.at.toLocal()),
                      trailing: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.end,
                        children: [
                          Text(
                            '${line.amount >= 0 ? '+' : '−'}${formatMoney(line.amount.abs(), c)}',
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w600,
                              color: line.amount >= 0 ? context.bot.moneyIn : theme.colorScheme.onSurface,
                            ),
                          ),
                          Text(formatMoney(line.balance, c), style: theme.textTheme.bodySmall),
                        ],
                      ),
                    ),
                ],
              ),
            ),
          ],
      ],
    );
  }
}
