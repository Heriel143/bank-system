import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:share_plus/share_plus.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/fees.dart';
import '../util/idempotency.dart';
import '../util/money.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import '../widgets/confirm_pin.dart';

/// A 13-digit account number, once spaces are gone.
final _accountNumber = RegExp(r'^\d{13}$');

String _digits(String s) => s.replaceAll(RegExp(r'\s'), '');

/// A transfer's status, in words, as the customer sees it.
String transferStatusText(AppLocalizations l, Transfer t) => switch (t.status) {
  TransferStatus.pendingReview => l.statusPendingReview,
  TransferStatus.posting => l.statusPosting,
  TransferStatus.posted => t.isReceived ? l.statusReceived : l.statusPosted,
  TransferStatus.rejected => l.statusRejected,
  TransferStatus.failed => l.statusFailed,
  TransferStatus.unknown => '',
};

/// What the customer is about to send, checked and looked up.
class TransferDraft {
  const TransferDraft({
    required this.from,
    required this.recipient,
    required this.amount,
    required this.note,
    required this.fee,
  });

  final Account from;
  final Recipient recipient;
  final int amount;
  final String note;

  /// Null when the app can't tell before sending.
  final int? fee;

  int get total => amount + (fee ?? 0);
}

enum _Step { details, confirm, result }

/// Sends money from one of the customer's accounts: to another of theirs, or
/// to someone else by account number or a saved recipient. Three steps: the
/// details, a confirmation with the recipient's name and the fee, and the
/// outcome.
class SendMoneyScreen extends ConsumerStatefulWidget {
  const SendMoneyScreen({super.key, this.fromAccountId, this.toAccountNumber});

  final String? fromAccountId;
  final String? toAccountNumber;

  @override
  ConsumerState<SendMoneyScreen> createState() => _SendMoneyScreenState();
}

class _SendMoneyScreenState extends ConsumerState<SendMoneyScreen> {
  final _form = GlobalKey<FormState>();
  final _number = TextEditingController();
  final _amount = TextEditingController();
  final _note = TextEditingController();

  _Step _step = _Step.details;
  String? _fromId;
  bool _own = false;
  String? _toOwnId;
  bool _busy = false;

  /// The server's or the lookup's objections, by field, until changed.
  Map<String, String> _fieldErrors = {};

  TransferDraft? _draft;

  /// The idempotency key of the transfer being confirmed: made when the
  /// customer reaches the confirmation, kept for every retry of the send,
  /// and dropped when they change the details.
  String? _key;

  /// The confirm token for [_key]: a retry of the same send brings it again.
  ({String key, String token})? _confirmed;
  Object? _sendError;
  Transfer? _result;

  @override
  void initState() {
    super.initState();
    _fromId = widget.fromAccountId;
    _number.text = widget.toAccountNumber ?? '';
  }

  @override
  void dispose() {
    _number.dispose();
    _amount.dispose();
    _note.dispose();
    super.dispose();
  }

  void _clearFieldError(String field) {
    if (_fieldErrors.containsKey(field)) setState(() => _fieldErrors = {..._fieldErrors}..remove(field));
  }

  Future<void> _review(List<Account> accounts) async {
    final l = context.l10n;
    setState(() => _fieldErrors = {});
    if (!_form.currentState!.validate()) return;
    final from = accounts.firstWhere((a) => a.id == _fromId);
    final amount = parseMoney(_amount.text, from.currency)!;
    Recipient recipient;
    if (_own) {
      final to = accounts.firstWhere((a) => a.id == _toOwnId);
      recipient = Recipient(accountNumber: to.accountNumber, name: to.product.name, currency: to.currency, own: true);
    } else {
      setState(() => _busy = true);
      try {
        recipient = await ref.read(apiProvider).lookup(_digits(_number.text));
      } on ApiException catch (e) {
        if (!mounted) return;
        setState(() => _busy = false);
        final field = e.fields['number'] ?? e.fields['to_account_number'];
        if (field != null) {
          final code = e.fieldCodes['number'] ?? e.fieldCodes['to_account_number'];
          setState(() => _fieldErrors = {'to_account_number': serverFieldText(l, 'to_account_number', code, field)});
          _form.currentState!.validate();
        } else {
          showError(context, e);
        }
        return;
      }
      if (!mounted) return;
      setState(() => _busy = false);
      final problem = recipient.accountNumber == from.accountNumber
          ? l.issueSameAccount
          : recipient.currency != from.currency
          ? l.issueCurrencyMismatch
          : null;
      if (problem != null) {
        setState(() => _fieldErrors = {'to_account_number': problem});
        _form.currentState!.validate();
        return;
      }
    }
    setState(() {
      _draft = TransferDraft(
        from: from,
        recipient: recipient,
        amount: amount,
        note: _note.text.trim(),
        fee: transferFee(from, own: recipient.own),
      );
      _key = newIdempotencyKey();
      _sendError = null;
      _step = _Step.confirm;
    });
  }

  void _backToDetails() => setState(() {
    _step = _Step.details;
    _key = null;
    _sendError = null;
  });

  Future<void> _send() async {
    // A second tap before the button greys out or goes: one send is enough.
    if (_busy || _step != _Step.confirm) return;
    final d = _draft!;
    final key = _key!;
    var token = _confirmed?.key == key ? _confirmed!.token : null;
    if (token == null) {
      // The sheet is modal: no second tap while it's up.
      token = await askToConfirm(context, title: context.l10n.payConfirmTitle);
      if (!mounted || token == null) return;
      _confirmed = (key: key, token: token);
    }
    setState(() {
      _busy = true;
      _sendError = null;
    });
    try {
      final t = await ref
          .read(apiProvider)
          .sendTransfer(
            d.from.id,
            TransferRequest(toAccountNumber: d.recipient.accountNumber, amount: d.amount, note: d.note),
            idempotencyKey: key,
            confirmToken: token,
          );
      ref.invalidate(accountsProvider);
      ref.invalidate(accountProvider(d.from.id));
      ref.invalidate(recentActivityProvider);
      if (!mounted) return;
      setState(() {
        _result = t;
        _step = _Step.result;
      });
    } on ApiException catch (e) {
      if (e.code == 'confirm_required') _confirmed = null; // too late, or used: ask again
      if (!mounted) return;
      final l = context.l10n;
      const formFields = {'to_account_number', 'amount', 'note'};
      if (e.fields.keys.any(formFields.contains)) {
        // Something to fix in the details: back to the form, with the reason
        // next to the field.
        setState(() {
          _fieldErrors = {
            for (final MapEntry(:key, :value) in e.fields.entries)
              if (formFields.contains(key)) key: serverFieldText(l, key, e.fieldCodes[key], value),
          };
          _backToDetails();
        });
        WidgetsBinding.instance.addPostFrameCallback((_) => _form.currentState?.validate());
      } else {
        // Shown on the confirmation; sending again reuses the same key, so a
        // transfer that did go through isn't made twice.
        setState(() => _sendError = e);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final title = switch (_step) {
      _Step.details => l.sendMoney,
      _Step.confirm => l.confirmTitle,
      _Step.result => l.sendMoney,
    };
    return PopScope(
      canPop: _step != _Step.confirm,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && _step == _Step.confirm && !_busy) _backToDetails();
      },
      child: Scaffold(
        // The receipt has its own glow, from the top; Done leads on.
        appBar: _step == _Step.result ? null : AppBar(title: Text(title)),
        body: switch (_step) {
          _Step.details => _details(context),
          _Step.confirm => _ConfirmView(
            draft: _draft!,
            busy: _busy,
            error: _sendError,
            onSend: _send,
            onChange: _backToDetails,
          ),
          _Step.result => _ResultView(transfer: _result!, draft: _draft!),
        },
      ),
    );
  }

  Widget _details(BuildContext context) {
    final l = context.l10n;
    final accounts = ref.watch(accountsProvider);
    return AsyncView(
      value: accounts,
      onRetry: () => ref.invalidate(accountsProvider),
      data: (all) {
        final usable = all.where((a) => a.status != 'closed').toList();
        if (usable.isEmpty) {
          return Center(
            child: Padding(padding: const EdgeInsets.all(24), child: Text(l.noAccountToSendFrom)),
          );
        }
        if (_fromId == null || !usable.any((a) => a.id == _fromId)) _fromId = usable.first.id;
        final from = usable.firstWhere((a) => a.id == _fromId);
        final others = usable.where((a) => a.id != from.id && a.currency == from.currency).toList();
        if (_toOwnId != null && !others.any((a) => a.id == _toOwnId)) _toOwnId = null;
        return Form(
          key: _form,
          child: FormWidth(
            child: ListView(
              padding: const EdgeInsets.all(16),
              children: [
                DropdownButtonFormField<String>(
                  key: const Key('from-account'),
                  initialValue: from.id,
                  isExpanded: true,
                  decoration: InputDecoration(labelText: l.fromAccount),
                  items: [
                    for (final a in usable)
                      DropdownMenuItem(
                        value: a.id,
                        child: Text(
                          '${a.product.name} · ${a.accountNumber}'
                          '${a.balance == null ? '' : ' · ${formatMoney(a.balance!, a.currency)}'}',
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                  ],
                  onChanged: _busy ? null : (id) => setState(() => _fromId = id),
                ),
                const SizedBox(height: 20),
                Text(l.toLabel, style: Theme.of(context).textTheme.labelLarge),
                const SizedBox(height: 8),
                SegmentedButton<bool>(
                  segments: [
                    ButtonSegment(
                      value: false,
                      label: Text(l.toSomeoneElse, key: const Key('to-other')),
                      icon: const Icon(Icons.person_outline),
                    ),
                    ButtonSegment(
                      value: true,
                      label: Text(l.toMyAccount, key: const Key('to-own')),
                      icon: const Icon(Icons.account_balance_wallet_outlined),
                    ),
                  ],
                  selected: {_own},
                  onSelectionChanged: (s) => setState(() {
                    _own = s.single;
                    _fieldErrors = {};
                  }),
                ),
                const SizedBox(height: 16),
                if (_own)
                  others.isEmpty
                      ? Padding(padding: const EdgeInsets.symmetric(vertical: 8), child: Text(l.noOtherAccount))
                      : DropdownButtonFormField<String>(
                          key: const Key('to-account'),
                          initialValue: _toOwnId,
                          isExpanded: true,
                          decoration: InputDecoration(labelText: l.chooseAccount),
                          items: [
                            for (final a in others)
                              DropdownMenuItem(
                                value: a.id,
                                child: Text('${a.product.name} · ${a.accountNumber}', overflow: TextOverflow.ellipsis),
                              ),
                          ],
                          validator: (v) => v == null ? l.issueRequired : null,
                          onChanged: (id) => setState(() => _toOwnId = id),
                        )
                else ...[
                  TextFormField(
                    key: const Key('to-number'),
                    controller: _number,
                    decoration: InputDecoration(labelText: l.recipientNumber, hintText: l.recipientNumberHint),
                    keyboardType: TextInputType.number,
                    inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d ]'))],
                    onChanged: (_) => _clearFieldError('to_account_number'),
                    validator: (v) {
                      if (!_accountNumber.hasMatch(_digits(v ?? ''))) {
                        return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAccountNumber;
                      }
                      return _fieldErrors['to_account_number'];
                    },
                  ),
                  _SavedRecipientChips(
                    currency: from.currency,
                    onPick: (b) => setState(() {
                      _number.text = b.accountNumber;
                      _fieldErrors = {..._fieldErrors}..remove('to_account_number');
                    }),
                  ),
                ],
                const SizedBox(height: 16),
                TextFormField(
                  key: const Key('amount'),
                  controller: _amount,
                  decoration: InputDecoration(labelText: l.amountIn(from.currency)),
                  style: Theme.of(context).textTheme.headlineMedium?.copyWith(fontWeight: FontWeight.w300),
                  // The keypad below types it; a hardware keyboard works too.
                  keyboardType: TextInputType.none,
                  inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d,. ]'))],
                  onChanged: (_) => _clearFieldError('amount'),
                  validator: (v) {
                    final minor = parseMoney(v ?? '', from.currency);
                    if (minor == null || minor <= 0) return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAmount;
                    return _fieldErrors['amount'];
                  },
                ),
                _LeftAfter(controller: _amount, from: from, own: _own),
                const SizedBox(height: 8),
                AmountKeypad(
                  controller: _amount,
                  currency: from.currency,
                  quickAmounts: from.currency == 'TZS' ? const [1000000, 2000000, 5000000, 10000000] : const [],
                  onChanged: (_) => setState(() => _clearFieldError('amount')),
                ),
                const SizedBox(height: 16),
                TextFormField(
                  key: const Key('note'),
                  controller: _note,
                  maxLength: 140,
                  decoration: InputDecoration(labelText: l.noteLabel, hintText: l.noteHint),
                  onChanged: (_) => _clearFieldError('note'),
                  validator: (_) => _fieldErrors['note'],
                ),
                const SizedBox(height: 16),
                BusyButton(
                  key: const Key('continue'),
                  label: l.continueLabel,
                  busy: _busy,
                  onPressed: _own && others.isEmpty ? null : () => _review(usable),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}

/// The customer's saved recipients in [currency], to fill in the number.
class _SavedRecipientChips extends ConsumerWidget {
  const _SavedRecipientChips({required this.currency, required this.onPick});

  final String currency;
  final void Function(Beneficiary) onPick;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final list = ref.watch(beneficiariesProvider).value ?? const [];
    final usable = list.where((b) => b.currency == currency && b.available).toList();
    if (usable.isEmpty) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.only(top: 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(context.l10n.recipientsTitle, style: Theme.of(context).textTheme.labelMedium),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            runSpacing: 4,
            children: [
              for (final b in usable)
                ActionChip(
                  key: Key('recipient-${b.id}'),
                  avatar: const Icon(Icons.person, size: 18),
                  label: Text(b.nickname),
                  onPressed: () => onPick(b),
                ),
            ],
          ),
        ],
      ),
    );
  }
}

class _ConfirmView extends StatelessWidget {
  const _ConfirmView({
    required this.draft,
    required this.busy,
    required this.error,
    required this.onSend,
    required this.onChange,
  });

  final TransferDraft draft;
  final bool busy;
  final Object? error;
  final VoidCallback onSend;
  final VoidCallback onChange;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final c = draft.from.currency;
    final r = draft.recipient;
    final fee = draft.fee;
    return FormWidth(
      child: ListView(
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
        children: [
          Text(
            r.own ? l.confirmOwnIntro : l.confirmIntro,
            style: theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
          ),
          const SizedBox(height: 20),
          Center(child: Initials(r.name, size: 56)),
          const SizedBox(height: 10),
          Text(
            r.name,
            key: const Key('recipient-name'),
            style: theme.textTheme.titleLarge,
            textAlign: TextAlign.center,
          ),
          Text(r.accountNumber, style: theme.textTheme.bodySmall, textAlign: TextAlign.center),
          const SizedBox(height: 16),
          Center(
            child: FittedBox(fit: BoxFit.scaleDown, child: BigAmount(draft.amount, c)),
          ),
          const SizedBox(height: 20),
          SolidCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                _Row(label: l.fromAccount, value: '${draft.from.product.name} · ${draft.from.accountNumber}'),
                if (draft.note.isNotEmpty) _Row(label: l.noteLabel, value: draft.note),
                _Row(label: l.amount, value: formatMoney(draft.amount, c), valueKey: const Key('amount-value')),
                _Row(
                  label: l.fee,
                  value: fee == null
                      ? l.feeUnknown
                      : fee == 0
                      ? l.feeFree
                      : formatMoney(fee, c),
                  valueKey: const Key('fee'),
                ),
                const Divider(height: 20),
                _Row(label: l.total, value: formatMoney(draft.total, c), valueKey: const Key('total'), strong: true),
                if (draft.from.balance != null)
                  _Row(
                    label: l.leftAfterLabel,
                    value: formatMoney(draft.from.balance! - draft.total, c),
                    valueKey: const Key('confirm-left'),
                  ),
              ],
            ),
          ),
          if (error != null) ...[
            const SizedBox(height: 12),
            NoticeCard(key: const Key('send-error'), text: sendErrorText(l, error!)),
          ],
          const SizedBox(height: 20),
          BusyButton(
            key: const Key('confirm-send'),
            label: l.confirmSend(formatMoney(draft.total, c)),
            busy: busy,
            onPressed: onSend,
          ),
          const SizedBox(height: 8),
          TextButton(key: const Key('change-details'), onPressed: busy ? null : onChange, child: Text(l.changeDetails)),
        ],
      ),
    );
  }
}

/// What the account will hold after this transfer and its fee, as the
/// customer types: a nudge, not a check (the server decides).
class _LeftAfter extends StatelessWidget {
  const _LeftAfter({required this.controller, required this.from, required this.own});

  final TextEditingController controller;
  final Account from;
  final bool own;

  @override
  Widget build(BuildContext context) {
    final balance = from.balance;
    if (balance == null) return const SizedBox.shrink();
    return ValueListenableBuilder(
      valueListenable: controller,
      builder: (context, value, _) {
        final amount = parseMoney(value.text, from.currency) ?? 0;
        final left = balance - amount - (amount > 0 ? (transferFee(from, own: own) ?? 0) : 0);
        final theme = Theme.of(context);
        return Padding(
          padding: const EdgeInsets.only(top: 6, left: 4),
          child: Text(
            context.l10n.leftAfter(formatMoney(left, from.currency)),
            key: const Key('left-after'),
            style: theme.textTheme.bodySmall?.copyWith(color: left < 0 ? theme.colorScheme.error : null),
          ),
        );
      },
    );
  }
}

/// A send's failure, in words: as anywhere else, but a reused key means the
/// customer changed a transfer that already went.
String sendErrorText(AppLocalizations l, Object error) {
  if (error is ApiException && error.code == 'conflict') return l.errTransferKeyReused;
  return errorText(l, error);
}

class _Row extends StatelessWidget {
  const _Row({required this.label, required this.value, this.valueKey, this.strong = false});

  final String label;
  final String value;
  final Key? valueKey;
  final bool strong;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final style = strong
        ? theme.textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700)
        : theme.textTheme.bodyLarge;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(child: Text(label, style: strong ? style : theme.textTheme.bodyMedium)),
          const SizedBox(width: 12),
          Expanded(
            flex: 2,
            child: Text(value, key: valueKey, style: style, textAlign: TextAlign.end),
          ),
        ],
      ),
    );
  }
}

class _ResultView extends StatelessWidget {
  const _ResultView({required this.transfer, required this.draft});

  final Transfer transfer;
  final TransferDraft draft;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final t = transfer;
    final (icon, color, title, body) = switch (t.status) {
      TransferStatus.posted => (
        Icons.check_circle,
        brandGreen,
        l.transferSentTitle,
        l.transferSentBody(draft.recipient.name, formatMoney(t.amount, t.currency)),
      ),
      TransferStatus.pendingReview => (Icons.hourglass_top, brandGold, l.transferReviewTitle, l.transferReviewBody),
      TransferStatus.rejected ||
      TransferStatus.failed => (Icons.cancel, theme.colorScheme.error, l.transferFailedTitle, l.transferFailedBody),
      _ => (Icons.schedule, brandGold, l.transferPostingTitle, l.transferPostingBody),
    };
    final status = transferStatusText(l, t);
    return KeyedSubtree(
      key: const Key('transfer-result'),
      child: ReceiptView(
        title: title,
        body: body,
        icon: icon,
        iconColor: color,
        amount: t.amount,
        currency: t.currency,
        reference: t.id,
        rows: [
          ValueRow(label: l.toLabel, value: '${draft.recipient.name} · ${t.toAccountNumber}'),
          ValueRow(
            label: l.fee,
            value: t.fee == 0 ? l.feeFree : formatMoney(t.fee, t.currency),
            valueKey: const Key('result-fee'),
          ),
          ValueRow(label: l.total, value: formatMoney(t.total, t.currency), strong: true),
        ],
        doneKey: const Key('done'),
        onDone: () => context.go('/home'),
        onShare: () => SharePlus.instance.share(
          ShareParams(text: l.shareTransferText(t.id, formatMoney(t.amount, t.currency), draft.recipient.name, status)),
        ),
        more: [
          const SizedBox(height: 8),
          TextButton(onPressed: () => context.pushReplacement('/transfers'), child: Text(l.viewTransfers)),
        ],
      ),
    );
  }
}

/// The customer's transfers, sent and received, newest first, a page at a time.
class TransfersScreen extends ConsumerStatefulWidget {
  const TransfersScreen({super.key});

  @override
  ConsumerState<TransfersScreen> createState() => _TransfersScreenState();
}

class _TransfersScreenState extends ConsumerState<TransfersScreen> {
  static const pageSize = 20;

  final _items = <Transfer>[];
  String? _cursor;
  bool _done = false;
  bool _loading = false;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _loadMore();
  }

  Future<void> _loadMore() async {
    if (_loading || _done) return;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final page = await ref.read(apiProvider).transfers(cursor: _cursor, limit: pageSize);
      if (!mounted) return;
      setState(() {
        _items.addAll(page.transfers);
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
      _items.clear();
      _cursor = null;
      _done = false;
    });
    await _loadMore();
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final dateFormat = DateFormat.yMMMd(Localizations.localeOf(context).toLanguageTag()).add_Hm();
    return Scaffold(
      appBar: AppBar(title: Text(l.transfersTitle)),
      floatingActionButton: FloatingActionButton.extended(
        heroTag: 'send',
        onPressed: () => context.push('/send'),
        icon: const Icon(Icons.send),
        label: Text(l.sendMoney),
      ),
      body: RefreshIndicator(
        onRefresh: _reload,
        child: FormWidth(
          child: ListView.builder(
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsets.only(bottom: 96),
            itemCount: _items.length + 1,
            itemBuilder: (context, i) {
              if (i == _items.length) {
                return Padding(
                  padding: const EdgeInsets.all(16),
                  child: Center(
                    child: _error != null
                        ? ErrorPanel(error: _error!, onRetry: _loadMore)
                        : _loading
                        ? const CircularProgressIndicator()
                        : _items.isEmpty
                        ? Padding(padding: const EdgeInsets.all(24), child: Text(l.noTransfers))
                        : _done
                        ? const SizedBox.shrink()
                        : OutlinedButton(key: const Key('load-more'), onPressed: _loadMore, child: Text(l.loadMore)),
                  ),
                );
              }
              final t = _items[i];
              final incoming = t.isReceived;
              final color = incoming ? context.bot.moneyIn : theme.colorScheme.onSurface;
              final settled = t.status == TransferStatus.posted;
              final details = [
                dateFormat.format(t.createdAt.toLocal()),
                if (t.note.isNotEmpty) t.note,
                if (!incoming && t.fee > 0) l.feeAmount(formatMoney(t.fee, t.currency)),
                if (t.status == TransferStatus.rejected && t.decisionReason.isNotEmpty)
                  l.declineReason(t.decisionReason),
              ];
              final waiting = t.status == TransferStatus.pendingReview || t.status == TransferStatus.posting;
              return Padding(
                key: Key('transfer-${t.id}'),
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Container(
                      width: 40,
                      height: 40,
                      decoration: BoxDecoration(
                        color: theme.cardTheme.color,
                        borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                      ),
                      child: Icon(incoming ? Icons.south_west : Icons.north_east, size: 18),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            incoming
                                ? l.transferFrom(t.fromAccountNumber)
                                : l.transferTo(t.toName.isEmpty ? t.toAccountNumber : t.toName),
                            style: theme.textTheme.titleSmall,
                          ),
                          Text(details.join(' · '), style: theme.textTheme.bodySmall),
                        ],
                      ),
                    ),
                    const SizedBox(width: 8),
                    Column(
                      crossAxisAlignment: CrossAxisAlignment.end,
                      children: [
                        Text(
                          '${incoming ? '+' : '−'}${formatMoney(t.amount, t.currency)}',
                          style: theme.textTheme.titleSmall?.copyWith(
                            fontWeight: FontWeight.w600,
                            color: color,
                            decoration: t.status == TransferStatus.rejected || t.status == TransferStatus.failed
                                ? TextDecoration.lineThrough
                                : null,
                          ),
                        ),
                        if (!settled) ...[
                          const SizedBox(height: 4),
                          StatusPill(transferStatusText(l, t), tone: waiting ? PillTone.peach : PillTone.overdue),
                        ],
                      ],
                    ),
                  ],
                ),
              );
            },
          ),
        ),
      ),
    );
  }
}
