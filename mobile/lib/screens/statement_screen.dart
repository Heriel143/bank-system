import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../util/money.dart';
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
  const StatementScreen({super.key, required this.accountId, this.now});

  final String accountId;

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
    final account = ref.watch(accountProvider(widget.accountId));
    final locale = Localizations.localeOf(context).toLanguageTag();
    return Scaffold(
      appBar: AppBar(title: Text(l.statementTitle)),
      body: AsyncView(
        value: account,
        onRetry: () => ref.invalidate(accountProvider(widget.accountId)),
        data: (a) {
          final months = statementMonths(a.openedAt.toLocal(), widget.now ?? DateTime.now());
          final month = _month ?? months.first;
          final statement = ref.watch(statementProvider((accountId: a.id, month: month)));
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.all(16),
              children: [
                Text('${a.product.name} · ${a.accountNumber}', style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 12),
                DropdownButtonFormField<String>(
                  key: const Key('statement-month'),
                  initialValue: month,
                  decoration: InputDecoration(labelText: l.statementMonth),
                  items: [
                    for (final m in months)
                      DropdownMenuItem(value: m, child: Text(DateFormat.yMMMM(locale).format(DateTime.parse('$m-01')))),
                  ],
                  onChanged: (m) => setState(() => _month = m),
                ),
                const SizedBox(height: 12),
                FilledButton.tonalIcon(
                  key: const Key('download-pdf'),
                  onPressed: _downloading ? null : () => _download(a, month),
                  icon: _downloading
                      ? const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2))
                      : const Icon(Icons.download),
                  label: Text(l.downloadPdf),
                ),
                const SizedBox(height: 16),
                AsyncView(
                  value: statement,
                  onRetry: () => ref.invalidate(statementProvider((accountId: a.id, month: month))),
                  data: (s) => _StatementBody(statement: s),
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
    final dateFormat = DateFormat.MMMd(Localizations.localeOf(context).toLanguageTag()).add_Hm();
    Widget row(String label, int amount, {Key? key, bool strong = false}) => Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        children: [
          Expanded(child: Text(label)),
          Text(
            formatMoney(amount, c),
            key: key,
            style: strong ? theme.textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700) : null,
          ),
        ],
      ),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              children: [
                row(l.openingBalance, s.opening, key: const Key('opening')),
                row(l.moneyIn, s.moneyIn, key: const Key('money-in')),
                row(l.moneyOut, s.moneyOut, key: const Key('money-out')),
                const Divider(),
                row(l.closingBalance, s.closing, key: const Key('closing'), strong: true),
              ],
            ),
          ),
        ),
        if (s.truncated)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 8),
            child: Text(l.statementTruncated, style: TextStyle(color: theme.colorScheme.error)),
          ),
        if (s.lines.isEmpty)
          Padding(
            padding: const EdgeInsets.all(24),
            child: Text(l.noStatementLines, textAlign: TextAlign.center),
          ),
        for (final line in s.lines)
          ListTile(
            contentPadding: EdgeInsets.zero,
            dense: true,
            title: Text(line.description.isEmpty ? '—' : line.description),
            subtitle: Text(dateFormat.format(line.at.toLocal())),
            trailing: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                Text(
                  '${line.amount >= 0 ? '+' : '−'}${formatMoney(line.amount.abs(), c)}',
                  style: theme.textTheme.titleSmall?.copyWith(
                    color: line.amount >= 0 ? theme.colorScheme.primary : theme.colorScheme.onSurface,
                  ),
                ),
                Text(formatMoney(line.balance, c), style: theme.textTheme.bodySmall),
              ],
            ),
          ),
      ],
    );
  }
}
