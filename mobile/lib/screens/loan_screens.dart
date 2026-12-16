import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/money.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';

/// Amber dark enough to read on a light background, for what's still waiting.
const pendingColor = Color(0xFF9A6700);

/// A calendar day, in the customer's language: "4 Jan 2027".
String formatDay(BuildContext context, DateTime day) =>
    DateFormat.yMMMd(Localizations.localeOf(context).toLanguageTag()).format(day);

/// A loan error, in words: as anywhere else, but the money for a repayment
/// comes from the repayment account, and borrowing needs an approved customer.
String loanErrorText(AppLocalizations l, Object error) {
  if (error is ApiException) {
    switch (error.code) {
      case 'insufficient_funds':
        return l.errRepayInsufficientFunds;
      case 'min_balance':
        return l.errRepayMinBalance;
      case 'customer_not_active':
        return l.errLoanCustomerNotActive;
    }
  }
  return errorText(l, error);
}

/// The server's objection to a loan's amount or term, with the product's
/// limits in words, when it gave the reason the app knows.
String loanFieldText(AppLocalizations l, LoanProduct p, String field, String? code, String message) {
  if (code == 'out_of_range') {
    if (field == 'amount') {
      return l.issueLoanAmount(formatMoney(p.minAmount, p.currency), formatMoney(p.maxAmount, p.currency));
    }
    if (field == 'term_months' || field == 'term') return l.issueLoanTerm(p.minTermMonths, p.maxTermMonths);
  }
  return serverFieldText(l, field, code, message);
}

String applicationStatusText(AppLocalizations l, LoanApplicationStatus s) => switch (s) {
  LoanApplicationStatus.submitted => l.appStatusSubmitted,
  LoanApplicationStatus.recommended => l.appStatusRecommended,
  LoanApplicationStatus.approved => l.appStatusApproved,
  LoanApplicationStatus.disbursed => l.appStatusDisbursed,
  LoanApplicationStatus.declined => l.appStatusDeclined,
  LoanApplicationStatus.rejected => l.appStatusRejected,
  LoanApplicationStatus.cancelled => l.appStatusCancelled,
  LoanApplicationStatus.unknown => '',
};

String applicationStatusBody(AppLocalizations l, LoanApplicationStatus s) => switch (s) {
  LoanApplicationStatus.submitted => l.appBodySubmitted,
  LoanApplicationStatus.recommended => l.appBodyRecommended,
  LoanApplicationStatus.approved => l.appBodyApproved,
  LoanApplicationStatus.disbursed => l.appBodyDisbursed,
  LoanApplicationStatus.declined => l.appBodyDeclined,
  LoanApplicationStatus.rejected => l.appBodyRejected,
  LoanApplicationStatus.cancelled => l.appBodyCancelled,
  LoanApplicationStatus.unknown => '',
};

PillTone applicationStatusTone(LoanApplicationStatus s) => switch (s) {
  LoanApplicationStatus.submitted || LoanApplicationStatus.recommended => PillTone.peach,
  LoanApplicationStatus.approved || LoanApplicationStatus.disbursed => PillTone.sage,
  LoanApplicationStatus.declined || LoanApplicationStatus.rejected => PillTone.overdue,
  _ => PillTone.lilac,
};

/// A loan's status, when it isn't simply active.
String? loanStatusText(AppLocalizations l, LoanStatus s) => switch (s) {
  LoanStatus.disbursing => l.loanStatusDisbursing,
  LoanStatus.closed => l.loanStatusClosed,
  LoanStatus.writtenOff => l.loanStatusWrittenOff,
  _ => null,
};

/// The customer's loans and applications, and the way to a new one.
class LoansScreen extends ConsumerWidget {
  const LoansScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final mine = ref.watch(myLoansProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.loansTitle)),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(myLoansProvider.future),
        child: AsyncView(
          value: mine,
          onRetry: () => ref.invalidate(myLoansProvider),
          data: (m) {
            // Disbursed applications are their loans now.
            final apps = m.applications.where((a) => a.status != LoanApplicationStatus.disbursed).toList();
            final loans = [
              ...m.loans.where((x) => x.status == LoanStatus.active || x.status == LoanStatus.disbursing),
              ...m.loans.where((x) => x.status != LoanStatus.active && x.status != LoanStatus.disbursing),
            ];
            return FormWidth(
              child: ListView(
                physics: const AlwaysScrollableScrollPhysics(),
                padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
                children: [
                  if (loans.isEmpty && apps.isEmpty)
                    EmptyState(
                      icon: Icons.savings_outlined,
                      title: l.loansTitle,
                      body: l.noLoans,
                      action: l.seeLoanOffers,
                      actionKey: const Key('see-offers'),
                      onAction: () => context.push('/loans/new'),
                    ),
                  for (final loan in loans) LoanCard(loan: loan),
                  if (apps.isNotEmpty) ...[
                    SectionTitle(l.loanApplications),
                    SolidCard(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                      child: Column(
                        children: [
                          for (final a in apps)
                            BotTile(
                              key: Key('application-${a.id}'),
                              icon: Icons.description_outlined,
                              title: '${a.product.name} · ${formatMoney(a.amount, a.product.currency)}',
                              subtitle: '${a.number} · ${formatDay(context, a.createdAt.toLocal())}',
                              trailing: StatusPill(
                                applicationStatusText(l, a.status),
                                tone: applicationStatusTone(a.status),
                              ),
                              onTap: () => context.push('/loans/applications/${a.id}'),
                            ),
                        ],
                      ),
                    ),
                  ],
                  const SizedBox(height: 16),
                  SolidCard(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                    child: BotTile(
                      key: const Key('borrow'),
                      icon: Icons.calculate_outlined,
                      title: l.whatCouldIBorrow,
                      subtitle: l.whatCouldIBorrowBody,
                      trailing: Icon(Icons.chevron_right, color: theme.colorScheme.onSurfaceVariant),
                      onTap: () => context.push('/loans/new'),
                    ),
                  ),
                ],
              ),
            );
          },
        ),
      ),
    );
  }
}

/// A loan in brief: what's left, and what's next.
class LoanCard extends StatelessWidget {
  const LoanCard({super.key, required this.loan});

  final Loan loan;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = loan.currency;
    final status = loanStatusText(l, loan.status);
    final next = loan.nextDue;
    final paid = next == null ? loan.termMonths : (next.number - 1).clamp(0, loan.termMonths);
    final late = loan.status == LoanStatus.active && loan.daysInArrears > 0;
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: SolidCard(
        key: Key('loan-${loan.id}'),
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
                      Text(loan.product.name, style: theme.textTheme.titleMedium),
                      Text(loan.number, style: theme.textTheme.bodySmall),
                    ],
                  ),
                ),
                if (status != null)
                  StatusPill(status, tone: PillTone.lilac)
                else if (late)
                  StatusPill(l.instOverdue, tone: PillTone.overdue)
                else if (loan.status == LoanStatus.active)
                  StatusPill(l.instalmentsPaid(paid, loan.termMonths), tone: PillTone.sage),
              ],
            ),
            const SizedBox(height: 14),
            Text(l.loanOutstanding, style: theme.textTheme.bodySmall),
            FittedBox(
              fit: BoxFit.scaleDown,
              alignment: Alignment.centerLeft,
              child: BigAmount(loan.outstanding, c, size: 34),
            ),
            if (loan.status == LoanStatus.active && loan.termMonths > 0) ...[
              const SizedBox(height: 12),
              ClipRRect(
                borderRadius: BorderRadius.circular(3),
                child: LinearProgressIndicator(value: paid / loan.termMonths, minHeight: 6),
              ),
            ],
            if (next != null) ...[
              const SizedBox(height: 10),
              Text(
                '${l.nextDue}: ${formatMoney(next.owed, c)} · ${l.dueOn(formatDay(context, next.dueDate))}',
                key: Key('loan-next-${loan.id}'),
                style: theme.textTheme.bodyMedium,
              ),
            ],
            if (late) ...[
              const SizedBox(height: 10),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                decoration: BoxDecoration(
                  color: context.bot.overdue.background,
                  borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                ),
                child: Row(
                  children: [
                    Icon(Icons.warning_amber, size: 18, color: context.bot.overdue.foreground),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        l.arrearsWarning(loan.daysInArrears, formatMoney(loan.overdue, c)),
                        style: theme.textTheme.bodyMedium?.copyWith(color: context.bot.overdue.foreground),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// A quote's numbers: the instalment, interest, fee and what the customer
/// receives.
class QuoteSummary extends StatelessWidget {
  const QuoteSummary({super.key, required this.quote});

  final LoanQuote quote;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = quote.product.currency;
    return FrostedCard(
      key: const Key('quote'),
      child: Padding(
        padding: EdgeInsets.zero,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(l.monthlyInstalment, style: theme.textTheme.labelMedium),
            Text(
              formatMoney(quote.instalment, c),
              key: const Key('quote-instalment'),
              style: theme.textTheme.displaySmall,
            ),
            Text(l.monthsCount(quote.termMonths), style: theme.textTheme.bodyMedium),
            const Divider(height: 24),
            ValueRow(label: l.amount, value: formatMoney(quote.amount, c)),
            ValueRow(
              label: l.totalInterest,
              value: formatMoney(quote.totalInterest, c),
              valueKey: const Key('quote-interest'),
            ),
            ValueRow(
              label: l.totalToRepay,
              value: formatMoney(quote.totalRepaid, c),
              valueKey: const Key('quote-total'),
            ),
            const Divider(height: 20),
            ValueRow(
              label: '${l.processingFee} (${formatRate(quote.product.processingFeeBps)})',
              value: formatMoney(quote.fee, c),
              valueKey: const Key('quote-fee'),
            ),
            ValueRow(
              label: l.netReceived,
              value: formatMoney(quote.netDisbursed, c),
              valueKey: const Key('quote-net'),
              strong: true,
            ),
          ],
        ),
      ),
    );
  }
}

/// A quote's schedule, folded until the customer opens it.
class QuoteSchedule extends StatelessWidget {
  const QuoteSchedule({super.key, required this.quote});

  final LoanQuote quote;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final c = quote.product.currency;
    return Card(
      clipBehavior: Clip.antiAlias,
      child: ExpansionTile(
        key: const Key('quote-schedule'),
        title: Text(l.repaymentSchedule),
        subtitle: Text(l.monthsCount(quote.schedule.length)),
        children: [
          for (final s in quote.schedule)
            ListTile(
              key: Key('quote-line-${s.number}'),
              dense: true,
              leading: CircleAvatar(radius: 14, child: Text('${s.number}', style: const TextStyle(fontSize: 12))),
              title: Text(formatDay(context, s.dueDate)),
              subtitle: Text(
                '${l.scheduleLine(formatMoney(s.principal, c), formatMoney(s.interest, c))}\n'
                '${l.balanceAfter(formatMoney(s.balance, c))}',
              ),
              isThreeLine: true,
              trailing: Text(formatMoney(s.payment, c), style: Theme.of(context).textTheme.titleSmall),
            ),
        ],
      ),
    );
  }
}

/// The loans on offer, and a calculator: an amount and a term give the
/// instalment, the interest, the fee, what arrives, and the schedule.
class LoanCalculatorScreen extends ConsumerStatefulWidget {
  const LoanCalculatorScreen({super.key, this.productId});

  final String? productId;

  @override
  ConsumerState<LoanCalculatorScreen> createState() => _LoanCalculatorScreenState();
}

class _LoanCalculatorScreenState extends ConsumerState<LoanCalculatorScreen> {
  final _form = GlobalKey<FormState>();
  final _amount = TextEditingController();
  String? _productId;
  int? _term;
  bool _busy = false;
  LoanQuote? _quote;
  Object? _error;
  Map<String, String> _fieldErrors = {};

  @override
  void initState() {
    super.initState();
    _productId = widget.productId;
  }

  @override
  void dispose() {
    _amount.dispose();
    super.dispose();
  }

  /// Something changed: the quote no longer holds.
  void _changed([String? field]) => setState(() {
    _quote = null;
    _error = null;
    if (field != null) _fieldErrors = {..._fieldErrors}..remove(field);
  });

  void _pick(LoanProduct p) => setState(() {
    _productId = p.id;
    _term = _term?.clamp(p.minTermMonths, p.maxTermMonths);
    _quote = null;
    _error = null;
    _fieldErrors = {};
  });

  static int _defaultTerm(LoanProduct p) => 12.clamp(p.minTermMonths, p.maxTermMonths);

  Future<void> _calculate(LoanProduct p) async {
    setState(() => _fieldErrors = {});
    if (!_form.currentState!.validate()) return;
    final amount = parseMoney(_amount.text, p.currency)!;
    final term = _term ?? _defaultTerm(p);
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final q = await ref.read(apiProvider).loanQuote(p.id, amount, term);
      if (mounted) setState(() => _quote = q);
    } on ApiException catch (e) {
      if (!mounted) return;
      final l = context.l10n;
      if (e.fields.isNotEmpty) {
        setState(() {
          _fieldErrors = {
            for (final MapEntry(:key, :value) in e.fields.entries)
              key == 'term' ? 'term_months' : key: loanFieldText(l, p, key, e.fieldCodes[key], value),
          };
        });
        _form.currentState!.validate();
      } else {
        setState(() => _error = e);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final products = ref.watch(loanProductsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.loanCalculatorTitle)),
      body: AsyncView(
        value: products,
        onRetry: () => ref.invalidate(loanProductsProvider),
        data: (list) {
          if (list.isEmpty) return Center(child: Text(l.noLoanProducts));
          if (_productId == null || !list.any((p) => p.id == _productId)) _productId = list.first.id;
          final p = list.firstWhere((x) => x.id == _productId);
          final term = _term ?? _defaultTerm(p);
          final quote = _quote;
          return Form(
            key: _form,
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.all(16),
                children: [
                  Text(l.chooseLoan, style: Theme.of(context).textTheme.labelLarge),
                  const SizedBox(height: 8),
                  for (final x in list) _ProductTile(product: x, selected: x.id == p.id, onTap: () => _pick(x)),
                  const SizedBox(height: 16),
                  TextFormField(
                    key: const Key('loan-amount'),
                    controller: _amount,
                    decoration: InputDecoration(
                      labelText: l.amountIn(p.currency),
                      helperText: l.loanRange(
                        formatMoney(p.minAmount, p.currency),
                        formatMoney(p.maxAmount, p.currency),
                      ),
                    ),
                    keyboardType: const TextInputType.numberWithOptions(decimal: true),
                    inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d,. ]'))],
                    onChanged: (_) => _changed('amount'),
                    validator: (v) {
                      final minor = parseMoney(v ?? '', p.currency);
                      if (minor == null || minor <= 0) {
                        return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAmount;
                      }
                      if (!p.allowsAmount(minor)) {
                        return l.issueLoanAmount(
                          formatMoney(p.minAmount, p.currency),
                          formatMoney(p.maxAmount, p.currency),
                        );
                      }
                      return _fieldErrors['amount'];
                    },
                  ),
                  const SizedBox(height: 16),
                  _AmountSlider(product: p, controller: _amount, onChanged: () => _changed('amount')),
                  const SizedBox(height: 12),
                  Row(
                    children: [
                      Expanded(child: Text(l.repayOver, style: Theme.of(context).textTheme.bodyMedium)),
                      Text(
                        l.monthsCount(term),
                        key: const Key('loan-term-value'),
                        style: Theme.of(context).textTheme.titleSmall,
                      ),
                    ],
                  ),
                  if (p.maxTermMonths > p.minTermMonths)
                    Slider(
                      key: ValueKey('loan-term-${p.id}'),
                      value: term.toDouble(),
                      min: p.minTermMonths.toDouble(),
                      max: p.maxTermMonths.toDouble(),
                      divisions: p.maxTermMonths - p.minTermMonths,
                      label: l.monthsCount(term),
                      semanticFormatterCallback: (v) => l.monthsCount(v.round()),
                      onChanged: (v) {
                        _term = v.round();
                        _changed('term_months');
                      },
                    ),
                  if (_fieldErrors['term_months'] != null)
                    Text(
                      _fieldErrors['term_months']!,
                      key: const Key('term-error'),
                      style: TextStyle(color: Theme.of(context).colorScheme.error),
                    ),
                  const SizedBox(height: 16),
                  BusyButton(
                    key: const Key('calculate'),
                    label: l.calculate,
                    busy: _busy,
                    onPressed: () => _calculate(p),
                  ),
                  if (_error != null) ...[
                    const SizedBox(height: 12),
                    NoticeCard(key: const Key('quote-error'), text: loanErrorText(l, _error!)),
                  ],
                  if (quote != null) ...[
                    const SizedBox(height: 16),
                    QuoteSummary(quote: quote),
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 8),
                      child: Text(l.quoteNote, style: Theme.of(context).textTheme.bodySmall),
                    ),
                    QuoteSchedule(quote: quote),
                    const SizedBox(height: 16),
                    BusyButton(
                      key: const Key('apply'),
                      label: l.applyForLoan,
                      onPressed: () => context.push(
                        Uri(
                          path: '/loans/apply',
                          queryParameters: {
                            'product': quote.product.id,
                            'amount': '${quote.amount}',
                            'term': '${quote.termMonths}',
                          },
                        ).toString(),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}

class _ProductTile extends StatelessWidget {
  const _ProductTile({required this.product, required this.selected, required this.onTap});

  final LoanProduct product;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final p = product;
    return Card(
      key: Key('loan-product-${p.code}'),
      clipBehavior: Clip.antiAlias,
      margin: const EdgeInsets.only(bottom: 8),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(BotTokens.radiusMd),
        side: BorderSide(color: selected ? theme.colorScheme.onSurface : Colors.transparent, width: 1.5),
      ),
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Row(
            children: [
              Icon(
                selected ? Icons.radio_button_checked : Icons.radio_button_unchecked,
                color: selected ? theme.colorScheme.onSurface : theme.colorScheme.outline,
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(p.name, style: theme.textTheme.titleMedium),
                    Text(
                      [
                        l.loanRate(formatRate(p.annualRateBps)),
                        l.loanTerms(p.minTermMonths, p.maxTermMonths),
                        l.loanFeeShort(formatRate(p.processingFeeBps)),
                      ].join(' · '),
                      style: theme.textTheme.bodySmall,
                    ),
                    Text(
                      l.loanRange(formatMoney(p.minAmount, p.currency), formatMoney(p.maxAmount, p.currency)),
                      style: theme.textTheme.bodySmall,
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Drags the amount between the product's limits, in round steps; the field
/// above still takes any amount typed.
class _AmountSlider extends StatelessWidget {
  const _AmountSlider({required this.product, required this.controller, required this.onChanged});

  final LoanProduct product;
  final TextEditingController controller;
  final VoidCallback onChanged;

  @override
  Widget build(BuildContext context) {
    final p = product;
    if (p.maxAmount <= p.minAmount) return const SizedBox.shrink();
    final range = p.maxAmount - p.minAmount;
    // A step of 10,000 major units, or finer when the range is small.
    var step = 1000000;
    while (step > 100 && range / step < 20) {
      step ~/= 10;
    }
    final divisions = (range / step).ceil().clamp(1, 500);
    return ValueListenableBuilder(
      valueListenable: controller,
      builder: (context, value, _) {
        final typed = parseMoney(value.text, p.currency) ?? p.minAmount;
        final at = typed.clamp(p.minAmount, p.maxAmount).toDouble();
        return Slider(
          key: const Key('loan-amount-slider'),
          value: at,
          min: p.minAmount.toDouble(),
          max: p.maxAmount.toDouble(),
          divisions: divisions,
          semanticFormatterCallback: (v) => formatMoney(v.round(), p.currency),
          onChanged: (v) {
            final minor = (p.minAmount + ((v - p.minAmount) / step).round() * step).clamp(p.minAmount, p.maxAmount);
            controller.text = formatMoney(minor, p.currency).replaceFirst(RegExp(r'^[^\d]+'), '');
            onChanged();
          },
        );
      },
    );
  }
}

/// Applying for the loan the calculator quoted: the customer's monthly
/// income, what it's for, and the account it's paid into and repaid from.
class LoanApplyScreen extends ConsumerStatefulWidget {
  const LoanApplyScreen({super.key, required this.productId, required this.amount, required this.term});

  final String productId;
  final int amount;
  final int term;

  @override
  ConsumerState<LoanApplyScreen> createState() => _LoanApplyScreenState();
}

class _LoanApplyScreenState extends ConsumerState<LoanApplyScreen> {
  final _form = GlobalKey<FormState>();
  final _income = TextEditingController();
  final _purpose = TextEditingController();
  String? _accountId;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;

  @override
  void dispose() {
    _income.dispose();
    _purpose.dispose();
    super.dispose();
  }

  void _clear(String field) {
    if (_fieldErrors.containsKey(field) || _error != null) {
      setState(() {
        _fieldErrors = {..._fieldErrors}..remove(field);
        _error = null;
      });
    }
  }

  Future<void> _submit(LoanQuote q) async {
    if (_busy) return; // a second tap while the first is on its way
    final l = context.l10n;
    setState(() {
      _fieldErrors = {};
      _error = null;
    });
    if (!_form.currentState!.validate()) return;
    setState(() => _busy = true);
    try {
      final app = await ref
          .read(apiProvider)
          .applyForLoan(
            LoanApplicationRequest(
              productId: q.product.id,
              amount: q.amount,
              termMonths: q.termMonths,
              purpose: _purpose.text.trim(),
              monthlyIncome: parseMoney(_income.text, q.product.currency)!,
              repaymentAccountId: _accountId!,
            ),
          );
      ref.invalidate(myLoansProvider);
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l.applicationSent)));
      context.pushReplacement('/loans/applications/${app.id}');
    } on ApiException catch (e) {
      if (!mounted) return;
      const formFields = {'purpose', 'monthly_income', 'repayment_account_id'};
      final mine = {
        for (final MapEntry(:key, :value) in e.fields.entries)
          if (formFields.contains(key)) key: loanFieldText(l, q.product, key, e.fieldCodes[key], value),
      };
      setState(() {
        _fieldErrors = mine;
        // Anything without a field here, the amount and term included.
        if (mine.length != e.fields.length || e.fields.isEmpty) _error = e;
      });
      if (mine.isNotEmpty) _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final key = (productId: widget.productId, amount: widget.amount, term: widget.term);
    final quote = ref.watch(loanQuoteProvider(key));
    final accounts = ref.watch(accountsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.applyTitle)),
      body: AsyncView(
        value: quote,
        onRetry: () => ref.invalidate(loanQuoteProvider(key)),
        data: (q) => AsyncView(
          value: accounts,
          onRetry: () => ref.invalidate(accountsProvider),
          data: (all) => _body(context, q, all),
        ),
      ),
    );
  }

  Widget _body(BuildContext context, LoanQuote q, List<Account> all) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = q.product.currency;
    final usable = all.where((a) => a.currency == c && a.status == 'active').toList();
    if (_accountId != null && !usable.any((a) => a.id == _accountId)) _accountId = null;
    if (_accountId == null && usable.length == 1) _accountId = usable.single.id;
    final income = parseMoney(_income.text, c);
    final stretched = income != null && income > 0 && q.instalment * 100 > income * 40;
    return Form(
      key: _form,
      child: FormWidth(
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(q.product.name, style: theme.textTheme.titleMedium),
                    const SizedBox(height: 8),
                    ValueRow(label: l.amount, value: formatMoney(q.amount, c), valueKey: const Key('apply-amount')),
                    ValueRow(label: l.loanTerm, value: l.monthsCount(q.termMonths)),
                    ValueRow(label: l.loanRateLabel, value: l.loanRate(formatRate(q.product.annualRateBps))),
                    ValueRow(
                      label: l.monthlyInstalment,
                      value: formatMoney(q.instalment, c),
                      valueKey: const Key('apply-instalment'),
                      strong: true,
                    ),
                    ValueRow(label: l.netReceived, value: formatMoney(q.netDisbursed, c)),
                  ],
                ),
              ),
            ),
            const SizedBox(height: 16),
            if (usable.isEmpty) ...[
              NoticeCard(key: const Key('no-loan-account'), text: l.noLoanAccount(c), icon: Icons.info_outline),
              const SizedBox(height: 8),
              OutlinedButton(onPressed: () => context.push('/accounts/open'), child: Text(l.openAccount)),
            ] else ...[
              DropdownButtonFormField<String>(
                key: const Key('loan-account'),
                initialValue: _accountId,
                isExpanded: true,
                decoration: InputDecoration(labelText: l.repaymentAccount, helperText: l.repaymentAccountHelp),
                items: [
                  for (final a in usable)
                    DropdownMenuItem(
                      value: a.id,
                      child: Text('${a.product.name} · ${a.accountNumber}', overflow: TextOverflow.ellipsis),
                    ),
                ],
                validator: (v) => v == null ? l.issueRequired : _fieldErrors['repayment_account_id'],
                onChanged: (id) {
                  _accountId = id;
                  _clear('repayment_account_id');
                },
              ),
              const SizedBox(height: 16),
              TextFormField(
                key: const Key('loan-income'),
                controller: _income,
                decoration: InputDecoration(labelText: l.monthlyIncome(c)),
                keyboardType: const TextInputType.numberWithOptions(decimal: true),
                inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d,. ]'))],
                onChanged: (_) {
                  _clear('monthly_income');
                  setState(() {}); // the affordability note
                },
                validator: (v) {
                  final minor = parseMoney(v ?? '', c);
                  if (minor == null || minor <= 0) return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAmount;
                  return _fieldErrors['monthly_income'];
                },
              ),
              if (stretched) ...[
                const SizedBox(height: 8),
                NoticeCard(
                  key: const Key('affordability'),
                  text: l.affordabilityWarning,
                  icon: Icons.info_outline,
                  error: false,
                ),
              ],
              const SizedBox(height: 16),
              TextFormField(
                key: const Key('loan-purpose'),
                controller: _purpose,
                maxLength: 300,
                maxLines: 2,
                decoration: InputDecoration(labelText: l.loanPurpose, hintText: l.loanPurposeHint),
                onChanged: (_) => _clear('purpose'),
                validator: (v) => (v ?? '').trim().isEmpty ? l.issueRequired : _fieldErrors['purpose'],
              ),
              if (_error != null) ...[
                const SizedBox(height: 8),
                NoticeCard(key: const Key('apply-error'), text: _applyErrorText(l, q.product, _error!)),
              ],
              const SizedBox(height: 16),
              BusyButton(
                key: const Key('submit-application'),
                label: l.sendApplication,
                busy: _busy,
                onPressed: () => _submit(q),
              ),
            ],
          ],
        ),
      ),
    );
  }

  /// The amount or term out of range: the product's limits, in words.
  String _applyErrorText(AppLocalizations l, LoanProduct p, Object e) {
    if (e is ApiException && e.fields.isNotEmpty) {
      return [
        for (final MapEntry(:key, :value) in e.fields.entries)
          if (!{'purpose', 'monthly_income', 'repayment_account_id'}.contains(key))
            loanFieldText(l, p, key, e.fieldCodes[key], value),
      ].join('\n');
    }
    return loanErrorText(l, e);
  }
}

/// An application: where it is, why it was refused, and a way to withdraw
/// it before approval.
class LoanApplicationScreen extends ConsumerStatefulWidget {
  const LoanApplicationScreen({super.key, required this.applicationId});

  final String applicationId;

  @override
  ConsumerState<LoanApplicationScreen> createState() => _LoanApplicationScreenState();
}

class _LoanApplicationScreenState extends ConsumerState<LoanApplicationScreen> {
  bool _busy = false;

  Future<void> _cancel() async {
    final l = context.l10n;
    final yes = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l.cancelApplicationQuestion),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.keepApplication)),
          TextButton(
            key: const Key('confirm-cancel'),
            onPressed: () => Navigator.pop(context, true),
            child: Text(l.cancelApplication),
          ),
        ],
      ),
    );
    if (yes != true || !mounted) return;
    setState(() => _busy = true);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ref.read(apiProvider).cancelLoanApplication(widget.applicationId);
      messenger.showSnackBar(SnackBar(content: Text(l.applicationCancelled)));
    } on ApiException catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(loanErrorText(l, e))));
    } finally {
      // Either way, show where it is now.
      ref.invalidate(myLoansProvider);
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final mine = ref.watch(myLoansProvider);
    final accounts = ref.watch(accountsProvider).value ?? const [];
    return Scaffold(
      appBar: AppBar(title: Text(l.loanApplications)),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(myLoansProvider.future),
        child: AsyncView(
          value: mine,
          onRetry: () => ref.invalidate(myLoansProvider),
          data: (m) {
            final a = m.applications.where((x) => x.id == widget.applicationId).firstOrNull;
            if (a == null) {
              return ListView(
                children: [Padding(padding: const EdgeInsets.all(32), child: Text(l.applicationNotFound))],
              );
            }
            final theme = Theme.of(context);
            final c = a.product.currency;
            final account = accounts.where((x) => x.id == a.repaymentAccountId).firstOrNull;
            final reason = a.refusalReason;
            return FormWidth(
              child: ListView(
                physics: const AlwaysScrollableScrollPhysics(),
                padding: const EdgeInsets.all(16),
                children: [
                  Row(
                    children: [
                      Expanded(child: Text(l.applicationTitle(a.number), style: theme.textTheme.titleLarge)),
                      StatusPill(
                        applicationStatusText(l, a.status),
                        key: const Key('application-status'),
                        tone: applicationStatusTone(a.status),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Text(
                    applicationStatusBody(l, a.status),
                    key: const Key('application-status-body'),
                    style: theme.textTheme.bodyLarge,
                  ),
                  if (reason.isNotEmpty) ...[
                    const SizedBox(height: 12),
                    NoticeCard(
                      key: const Key('refusal-reason'),
                      text: l.declineReason(reason),
                      icon: Icons.info_outline,
                    ),
                  ],
                  const SizedBox(height: 16),
                  Card(
                    child: Padding(
                      padding: const EdgeInsets.all(16),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(a.product.name, style: theme.textTheme.titleMedium),
                          const SizedBox(height: 8),
                          ValueRow(label: l.amount, value: formatMoney(a.amount, c)),
                          ValueRow(label: l.loanTerm, value: l.monthsCount(a.termMonths)),
                          ValueRow(label: l.monthlyInstalment, value: formatMoney(a.instalment, c)),
                          ValueRow(label: l.loanPurpose, value: a.purpose),
                          if (account != null)
                            ValueRow(
                              label: l.repaymentAccount,
                              value: '${account.product.name} · ${account.accountNumber}',
                            ),
                          ValueRow(label: l.appliedOn, value: formatDay(context, a.createdAt.toLocal())),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 16),
                  if (a.status == LoanApplicationStatus.disbursed && a.loanId != null)
                    BusyButton(
                      key: const Key('see-loan'),
                      label: l.seeLoan,
                      onPressed: () => context.pushReplacement('/loans/${a.loanId}'),
                    ),
                  if (a.status.canCancel)
                    OutlinedButton(
                      key: const Key('cancel-application'),
                      onPressed: _busy ? null : _cancel,
                      style: OutlinedButton.styleFrom(
                        minimumSize: const Size.fromHeight(48),
                        foregroundColor: theme.colorScheme.error,
                      ),
                      child: Text(l.cancelApplication),
                    ),
                ],
              ),
            );
          },
        ),
      ),
    );
  }
}
