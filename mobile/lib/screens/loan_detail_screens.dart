import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/idempotency.dart';
import '../util/money.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import '../widgets/confirm_pin.dart';
import 'loan_screens.dart';

/// Whether a failed repayment may still have reached the bank: no answer,
/// a server fault, or a payment on the loan still posting. Then sending
/// again must carry the same idempotency key; a definite refusal doesn't.
bool repaymentOutcomeUnknown(Object error) {
  if (error is! ApiException) return true;
  final status = error.status;
  return error.isNetwork || status == null || status >= 500 || status == 429 || error.code == 'loan_busy';
}

/// A loan: what's left, what's next, arrears, the schedule and payments, and
/// a way to repay or pay it off.
class LoanScreen extends ConsumerWidget {
  const LoanScreen({super.key, required this.loanId});

  final String loanId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final loan = ref.watch(loanProvider(loanId));
    return Scaffold(
      appBar: AppBar(title: Text(loan.value?.number ?? l.loansTitle)),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(loanProvider(loanId).future),
        child: AsyncView(
          value: loan,
          onRetry: () => ref.invalidate(loanProvider(loanId)),
          data: (x) => _LoanView(loan: x),
        ),
      ),
    );
  }
}

class _LoanView extends StatelessWidget {
  const _LoanView({required this.loan});

  final Loan loan;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = loan.currency;
    final next = loan.nextDue;
    final active = loan.status == LoanStatus.active;
    final status = loanStatusText(l, loan.status);
    final payments = loan.repayments;
    final paid = loan.schedule.where((i) => i.status == InstalmentStatus.paid).length;
    return FormWidth(
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
        children: [
          FrostedCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(child: Text(loan.product.name, style: theme.textTheme.titleMedium)),
                    if (status != null)
                      StatusPill(status, tone: PillTone.lilac)
                    else if (active && loan.termMonths > 0)
                      StatusPill(l.instalmentsPaid(paid, loan.termMonths), tone: PillTone.sage),
                  ],
                ),
                const SizedBox(height: 12),
                Text(l.loanOutstanding, style: theme.textTheme.bodySmall),
                FittedBox(
                  fit: BoxFit.scaleDown,
                  alignment: Alignment.centerLeft,
                  child: BigAmount(loan.outstanding, c, key: const Key('loan-outstanding')),
                ),
                if (active && loan.termMonths > 0) ...[
                  const SizedBox(height: 12),
                  ClipRRect(
                    borderRadius: BorderRadius.circular(3),
                    child: LinearProgressIndicator(value: paid / loan.termMonths, minHeight: 6),
                  ),
                ],
                const Divider(height: 28),
                ValueRow(label: l.loanBorrowed, value: formatMoney(loan.principal, c)),
                ValueRow(label: l.loanRateLabel, value: l.loanRate(formatRate(loan.annualRateBps))),
                ValueRow(label: l.loanTerm, value: l.monthsCount(loan.termMonths)),
                ValueRow(label: l.monthlyInstalment, value: formatMoney(loan.instalment, c)),
              ],
            ),
          ),
          const SizedBox(height: 12),
          if (loan.status == LoanStatus.disbursing)
            NoticeCard(text: l.loanDisbursingBody, icon: Icons.schedule, error: false),
          if (loan.status == LoanStatus.closed)
            NoticeCard(key: const Key('loan-closed'), text: l.loanClosedBody, icon: Icons.check_circle, error: false),
          if (active && loan.overdue > 0)
            Container(
              key: const Key('arrears-warning'),
              margin: const EdgeInsets.only(bottom: 12),
              padding: const EdgeInsets.all(16),
              decoration: BoxDecoration(
                color: context.bot.overdue.background,
                borderRadius: BorderRadius.circular(BotTokens.radiusMd),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Icon(Icons.warning_amber, color: context.bot.overdue.foreground),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          loan.daysInArrears > 0
                              ? l.arrearsWarning(loan.daysInArrears, formatMoney(loan.overdue, c))
                              : l.dueNowWarning(formatMoney(loan.overdue, c)),
                          style: theme.textTheme.titleSmall?.copyWith(color: context.bot.overdue.foreground),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 6),
                  Text(
                    l.penaltyNote(loan.product.graceDays, formatRate(loan.product.penaltyBps)),
                    style: theme.textTheme.bodyMedium?.copyWith(color: context.bot.overdue.foreground),
                  ),
                  const SizedBox(height: 12),
                  FilledButton(
                    key: const Key('pay-overdue'),
                    style: FilledButton.styleFrom(
                      backgroundColor: context.bot.overdue.foreground,
                      foregroundColor: Colors.white,
                    ),
                    onPressed: () => context.push('/loans/${loan.id}/repay?overdue=1'),
                    child: Text(l.payOverdue),
                  ),
                ],
              ),
            ),
          if (next != null)
            SolidCard(
              key: const Key('next-due'),
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              child: BotTile(
                icon: Icons.event,
                title: l.nextDue,
                subtitle: l.dueOn(formatDay(context, next.dueDate)),
                trailing: Text(
                  formatMoney(next.owed, c),
                  key: const Key('next-due-amount'),
                  style: theme.textTheme.titleMedium,
                ),
              ),
            ),
          if (active) ...[
            const SizedBox(height: 12),
            BusyButton(
              key: const Key('repay'),
              label: l.repayNow,
              onPressed: () => context.push('/loans/${loan.id}/repay'),
            ),
            const SizedBox(height: 8),
            OutlinedButton(
              key: const Key('payoff'),
              onPressed: () => context.push('/loans/${loan.id}/repay?payoff=1'),
              child: Text(l.payOff),
            ),
          ],
          if (loan.schedule.isNotEmpty) ...[
            SectionTitle(l.repaymentSchedule),
            SolidCard(
              padding: const EdgeInsets.symmetric(vertical: 4),
              child: Column(
                children: [for (final i in loan.schedule) _InstalmentTile(line: i, currency: c)],
              ),
            ),
          ],
          SectionTitle(l.loanPayments),
          if (payments.isEmpty)
            Padding(padding: const EdgeInsets.symmetric(vertical: 8), child: Text(l.noLoanPayments))
          else
            SolidCard(
              padding: const EdgeInsets.symmetric(vertical: 4),
              child: Column(
                children: [
                  for (final p in payments)
                    ListTile(
                      key: Key('payment-${p.id}'),
                      dense: true,
                      title: Text(formatDay(context, p.createdAt.toLocal())),
                      subtitle: Text(
                        [
                          switch (p.source) {
                            'app' => l.paymentSourceApp,
                            'branch' => l.paymentSourceBranch,
                            'auto' => l.paymentSourceAuto,
                            _ => p.source,
                          },
                          if (p.status == 'failed')
                            loanErrorText(l, ApiException(code: p.failureReason, message: p.failureReason)),
                          if (p.status == 'posting') l.statusPosting,
                        ].join(' · '),
                      ),
                      trailing: Text(
                        formatMoney(p.amount, c),
                        style: theme.textTheme.titleSmall?.copyWith(
                          decoration: p.status == 'failed' ? TextDecoration.lineThrough : null,
                        ),
                      ),
                    ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

class _InstalmentTile extends StatelessWidget {
  const _InstalmentTile({required this.line, required this.currency});

  final InstalmentLine line;
  final String currency;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final i = line;
    String m(int v) => formatMoney(v, currency);
    final (label, tone) = switch (i.status) {
      InstalmentStatus.paid => (l.instPaid, PillTone.sage),
      InstalmentStatus.overdue => (l.instOverdue, PillTone.overdue),
      _ => (l.instDue, PillTone.lilac),
    };
    final pill = switch (tone) {
      PillTone.sage => context.bot.sage,
      PillTone.overdue => context.bot.overdue,
      PillTone.peach => context.bot.peach,
      PillTone.lilac => context.bot.lilac,
    };
    final details = [
      l.scheduleLine(m(i.principal), m(i.interest)),
      if (i.penalty > 0) l.penaltyAmount(m(i.penalty)),
      if (i.paid > 0 && i.status != InstalmentStatus.paid) l.instPaidPart(m(i.paid), m(i.payment)),
    ];
    return Padding(
      key: Key('instalment-${i.number}'),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 28,
            height: 28,
            alignment: Alignment.center,
            decoration: BoxDecoration(color: pill.background, shape: BoxShape.circle),
            child: Text('${i.number}', style: theme.textTheme.labelSmall?.copyWith(color: pill.foreground)),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(formatDay(context, i.dueDate), style: theme.textTheme.titleSmall),
                Text(details.join('\n'), style: theme.textTheme.bodySmall),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Column(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Text(m(i.payment), style: theme.textTheme.titleSmall),
              const SizedBox(height: 4),
              StatusPill(label, tone: tone),
            ],
          ),
        ],
      ),
    );
  }
}

enum _Step { details, confirm, result }

/// Paying toward a loan from its repayment account, or paying it off. Each
/// payment the customer confirms gets a new idempotency key, kept for every
/// retry while its outcome is unknown.
class RepayLoanScreen extends ConsumerStatefulWidget {
  const RepayLoanScreen({super.key, required this.loanId, this.payoff = false, this.overdue = false});

  final String loanId;
  final bool payoff;

  /// Open with the overdue amount filled in.
  final bool overdue;

  @override
  ConsumerState<RepayLoanScreen> createState() => _RepayLoanScreenState();
}

class _RepayLoanScreenState extends ConsumerState<RepayLoanScreen> {
  final _form = GlobalKey<FormState>();
  final _amount = TextEditingController();

  late _Step _step = widget.payoff ? _Step.confirm : _Step.details;
  int? _amountMinor;

  /// The key of the payment being confirmed.
  String? _key;

  /// The confirm token for [_key]: a retry of the same payment brings it again.
  ({String key, String token})? _confirmed;
  bool _busy = false;
  String? _error;
  String? _amountError;
  Repayment? _result;

  LoanPayoff? _payoff;
  Object? _payoffError;
  bool _prefilled = false;

  @override
  void initState() {
    super.initState();
    if (widget.payoff) _loadPayoff();
  }

  @override
  void dispose() {
    _amount.dispose();
    super.dispose();
  }

  Future<void> _loadPayoff() async {
    setState(() => _payoffError = null);
    try {
      final p = await ref.read(apiProvider).loanPayoff(widget.loanId);
      if (!mounted) return;
      setState(() {
        if (_payoff?.amount != p.amount) _key = newIdempotencyKey();
        _payoff = p;
        _amountMinor = p.amount;
      });
    } on ApiException catch (e) {
      if (mounted) setState(() => _payoffError = e);
    }
  }

  void _review(Loan loan) {
    setState(() => _amountError = null);
    if (!_form.currentState!.validate()) return;
    setState(() {
      _amountMinor = parseMoney(_amount.text, loan.currency);
      _key = newIdempotencyKey();
      _error = null;
      _step = _Step.confirm;
    });
  }

  void _backToDetails() => setState(() {
    _step = _Step.details;
    _key = null;
    _error = null;
  });

  void _refreshAfterPayment(Loan loan) {
    ref.invalidate(loanProvider(loan.id));
    ref.invalidate(myLoansProvider);
    ref.invalidate(accountsProvider);
    ref.invalidate(recentActivityProvider);
    ref.invalidate(accountProvider(loan.repaymentAccountId));
  }

  Future<void> _pay(Loan loan) async {
    if (_busy) return; // a second tap while the first is on its way
    final l = context.l10n;
    final key = _key!;
    var token = _confirmed?.key == key ? _confirmed!.token : null;
    if (token == null) {
      // The sheet is modal: no second tap while it's up.
      token = await askToConfirm(context, title: l.payConfirmTitle);
      if (!mounted || token == null) return;
      _confirmed = (key: key, token: token);
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final r = await ref.read(apiProvider).repayLoan(loan.id, _amountMinor!, idempotencyKey: key, confirmToken: token);
      _refreshAfterPayment(loan);
      if (!mounted) return;
      if (r.status == RepaymentStatus.failed) {
        // Refused by the ledger, maybe on an earlier try with this key: a
        // fresh attempt is a new payment.
        setState(() {
          _error = loanErrorText(l, ApiException(code: r.failureReason, message: r.failureReason, status: 422));
          _key = newIdempotencyKey();
        });
        return;
      }
      setState(() {
        _result = r;
        _step = _Step.result;
      });
    } on ApiException catch (e) {
      if (e.code == 'confirm_required') _confirmed = null; // too late, or used: ask again
      if (!mounted) return;
      if (!repaymentOutcomeUnknown(e)) {
        _refreshAfterPayment(loan);
        _key = newIdempotencyKey();
      }
      if (!widget.payoff && e.fields.containsKey('amount')) {
        setState(() {
          _amountError = serverFieldText(l, 'amount', e.fieldCodes['amount'], e.fields['amount']!);
          _backToDetails();
        });
        WidgetsBinding.instance.addPostFrameCallback((_) => _form.currentState?.validate());
      } else if (widget.payoff && e.code == 'payoff_amount') {
        // Interest accrued since the quote: show the new amount.
        await _loadPayoff();
        if (mounted) setState(() => _error = l.errPayoffChanged);
      } else {
        setState(() => _error = loanErrorText(l, e));
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final loan = ref.watch(loanProvider(widget.loanId));
    return PopScope(
      canPop: _step != _Step.confirm || widget.payoff,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && _step == _Step.confirm && !_busy) _backToDetails();
      },
      child: Scaffold(
        appBar: AppBar(
          title: Text(widget.payoff ? l.payOffTitle : l.repayTitle),
          automaticallyImplyLeading: _step != _Step.result,
        ),
        body: switch (_step) {
          // Once paid, the loan is fetched again: keep showing the outcome.
          _Step.result => _resultView(context, loan.value),
          _ => AsyncView(
            value: loan,
            onRetry: () => ref.invalidate(loanProvider(widget.loanId)),
            data: (x) => _step == _Step.details ? _details(context, x) : _confirm(context, x),
          ),
        },
      ),
    );
  }

  Account? _account(Loan loan) => (ref.watch(accountsProvider).value ?? const <Account>[])
      .where((a) => a.id == loan.repaymentAccountId)
      .firstOrNull;

  Widget _accountRow(BuildContext context, Loan loan) {
    final l = context.l10n;
    final a = _account(loan);
    return ValueRow(
      label: l.fromAccount,
      value: a == null
          ? l.repaymentAccount
          : '${a.product.name} · ${a.accountNumber}'
                '${a.balance == null ? '' : '\n${formatMoney(a.balance!, a.currency)}'}',
    );
  }

  Widget _details(BuildContext context, Loan loan) {
    final l = context.l10n;
    final c = loan.currency;
    final next = loan.nextDue;
    void fill(int v) => setState(() {
      _amount.text = formatMoney(v, c).replaceFirst(RegExp(r'^[^\d]+'), '');
      _amountError = null;
    });
    if (widget.overdue && !_prefilled && loan.overdue > 0) {
      _prefilled = true;
      _amount.text = formatMoney(loan.overdue, c).replaceFirst(RegExp(r'^[^\d]+'), '');
    }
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
                  children: [
                    ValueRow(label: loan.product.name, value: loan.number),
                    ValueRow(label: l.loanOutstanding, value: formatMoney(loan.outstanding, c)),
                    _accountRow(context, loan),
                  ],
                ),
              ),
            ),
            const SizedBox(height: 16),
            TextFormField(
              key: const Key('repay-amount'),
              controller: _amount,
              decoration: InputDecoration(labelText: l.amountIn(c), helperText: l.repayAmountHelp),
              keyboardType: const TextInputType.numberWithOptions(decimal: true),
              inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d,. ]'))],
              onChanged: (_) {
                if (_amountError != null) setState(() => _amountError = null);
              },
              validator: (v) {
                final minor = parseMoney(v ?? '', c);
                if (minor == null || minor <= 0) return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAmount;
                return _amountError;
              },
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              children: [
                if (loan.overdue > 0)
                  ActionChip(
                    key: const Key('fill-overdue'),
                    label: Text(l.fillOverdue(formatMoney(loan.overdue, c))),
                    onPressed: () => fill(loan.overdue),
                  ),
                if (next != null && next.owed != loan.overdue)
                  ActionChip(
                    key: const Key('fill-due'),
                    label: Text(l.fillDue(formatMoney(next.owed, c))),
                    onPressed: () => fill(next.owed),
                  ),
              ],
            ),
            const SizedBox(height: 16),
            BusyButton(key: const Key('continue'), label: l.continueLabel, onPressed: () => _review(loan)),
          ],
        ),
      ),
    );
  }

  Widget _confirm(BuildContext context, Loan loan) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = loan.currency;
    final payoff = _payoff;
    if (widget.payoff && payoff == null) {
      return _payoffError != null
          ? ErrorPanel(error: _payoffError!, onRetry: _loadPayoff)
          : const Center(child: CircularProgressIndicator());
    }
    final amount = _amountMinor!;
    return FormWidth(
      child: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          Text(widget.payoff ? l.payoffIntro : l.confirmRepayIntro, style: theme.textTheme.bodyLarge),
          const SizedBox(height: 16),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  ValueRow(label: loan.product.name, value: loan.number),
                  _accountRow(context, loan),
                  const Divider(height: 24),
                  if (payoff != null) ...[
                    ValueRow(
                      label: l.payoffOverdue,
                      value: formatMoney(payoff.overdue, c),
                      valueKey: const Key('payoff-overdue'),
                    ),
                    ValueRow(
                      label: l.payoffPrincipal,
                      value: formatMoney(payoff.principalOutstanding, c),
                      valueKey: const Key('payoff-principal'),
                    ),
                    ValueRow(
                      label: l.payoffInterest,
                      value: formatMoney(payoff.accruedInterest, c),
                      valueKey: const Key('payoff-interest'),
                    ),
                    const Divider(height: 20),
                  ],
                  ValueRow(
                    label: l.total,
                    value: formatMoney(amount, c),
                    valueKey: const Key('repay-total'),
                    strong: true,
                  ),
                  if (payoff != null) ...[
                    const SizedBox(height: 8),
                    Text(l.payoffAsOf(formatDay(context, payoff.asOf)), style: theme.textTheme.bodySmall),
                  ],
                ],
              ),
            ),
          ),
          if (_error != null) ...[const SizedBox(height: 12), NoticeCard(key: const Key('repay-error'), text: _error!)],
          const SizedBox(height: 20),
          BusyButton(
            key: const Key('confirm-repay'),
            label: l.confirmPay(formatMoney(amount, c)),
            busy: _busy,
            onPressed: () => _pay(loan),
          ),
          if (!widget.payoff) ...[
            const SizedBox(height: 8),
            TextButton(
              key: const Key('change-details'),
              onPressed: _busy ? null : _backToDetails,
              child: Text(l.changeDetails),
            ),
          ],
        ],
      ),
    );
  }

  Widget _resultView(BuildContext context, Loan? loan) {
    final l = context.l10n;
    final r = _result!;
    final c = loan?.currency ?? 'TZS';
    final number = loan?.number ?? '';
    final (icon, color, title, body) = switch (r.status) {
      RepaymentStatus.posted when widget.payoff => (
        Icons.check_circle,
        brandGreen,
        l.paidOffTitle,
        l.paidOffBody(number),
      ),
      RepaymentStatus.posted => (
        Icons.check_circle,
        brandGreen,
        l.repaidTitle,
        l.repaidBody(formatMoney(r.amount, c), number),
      ),
      _ => (Icons.schedule, brandGold, l.repayPostingTitle, l.repayPostingBody),
    };
    return KeyedSubtree(
      key: const Key('repay-result'),
      child: ReceiptView(
        title: title,
        body: body,
        icon: icon,
        iconColor: color,
        amount: r.amount,
        currency: c,
        reference: r.id,
        rows: [
          if (loan != null) ValueRow(label: loan.product.name, value: number),
          if (r.prepaid > 0 && !widget.payoff)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(l.prepaidNote(formatMoney(r.prepaid, c)), key: const Key('prepaid-note')),
            ),
        ],
        doneKey: const Key('back-to-loan'),
        onDone: () => context.canPop() ? context.pop() : context.go('/loans/${widget.loanId}'),
      ),
    );
  }
}
