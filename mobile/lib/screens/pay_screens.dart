import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:mobile_scanner/mobile_scanner.dart';
import 'package:share_plus/share_plus.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/fees.dart';
import '../util/idempotency.dart';
import '../util/money.dart';
import '../util/tanqr.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import '../widgets/confirm_pin.dart';

part 'card_screens.dart';
part 'cash_screens.dart';
part 'order_screens.dart';
part 'request_screens.dart';
part 'scan_screen.dart';

// The Pay tab, and paying out of the bank: to another bank or a phone
// wallet over TIPS, a government bill by its GePG control number, and the
// billers. Each asks the network who is paid before any money moves, shows
// the charge, asks once more with the amount, then the PIN or fingerprint.

/// One tile of the Pay hub: an icon on a coloured square, and its name.
class _Tile {
  const _Tile(this.id, this.label, this.icon, this.tone, {this.route});

  final String id;
  final String label;
  final IconData icon;
  final _Tone tone;

  /// Where it goes; null until it arrives in BOT.
  final String? route;
}

enum _Tone { ink, lilac, peach, sage }

/// The Pay tab: every way to pay, in three groups, as tiles.
class PayScreen extends StatelessWidget {
  const PayScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final sections = [
      (
        l.paySectionSend,
        [
          _Tile('bot', l.payTileBot, Icons.north_east, _Tone.ink, route: '/send'),
          _Tile('banks', l.payTileBanks, Icons.account_balance_outlined, _Tone.lilac, route: '/pay/tips?to=bank'),
          _Tile('wallet', l.payTileWallet, Icons.smartphone, _Tone.lilac, route: '/pay/tips?to=wallet'),
          _Tile('request', l.payTileRequest, Icons.south_west, _Tone.lilac, route: '/requests'),
        ],
      ),
      (
        l.paySectionBills,
        [
          _Tile('gepg', l.payTileGepg, Icons.account_balance, _Tone.ink, route: '/pay/gepg'),
          _Tile('luku', l.payTileLuku, Icons.bolt, _Tone.peach, route: '/pay/bill/LUKU'),
          _Tile('water', l.payTileWater, Icons.water_drop_outlined, _Tone.peach, route: '/pay/bills/water'),
          _Tile('tv', l.payTileTv, Icons.tv, _Tone.peach, route: '/pay/bills/tv'),
          _Tile('airtime', l.payTileAirtime, Icons.phone_android, _Tone.peach, route: '/pay/bills/airtime'),
          _Tile('school', l.payTileSchool, Icons.school_outlined, _Tone.peach, route: '/pay/bills/school'),
          _Tile('insurance', l.payTileInsurance, Icons.shield_outlined, _Tone.peach, route: '/pay/bills/insurance'),
          _Tile('merchant', l.payTileMerchant, Icons.storefront_outlined, _Tone.peach, route: '/pay/bill/MERCHANT'),
        ],
      ),
      (
        l.paySectionCash,
        [
          _Tile('withdraw', l.payTileWithdraw, Icons.south, _Tone.ink, route: '/withdraw'),
          _Tile('agents', l.payTileAgents, Icons.place_outlined, _Tone.sage, route: '/agents'),
          _Tile('standing', l.payTileStanding, Icons.autorenew, _Tone.sage, route: '/standing-orders'),
          _Tile('limits', l.payTileLimits, Icons.bar_chart, _Tone.sage, route: '/limits'),
        ],
      ),
    ];
    return Scaffold(
      body: GlowBackground(
        child: SafeArea(
          child: FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 24, 20, 24),
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Semantics(header: true, child: Text(l.payTitle, style: theme.textTheme.headlineMedium)),
                    ),
                    FilledButton.icon(
                      key: const Key('scan-qr'),
                      onPressed: () => context.push('/scan'),
                      icon: const Icon(Icons.qr_code_scanner, size: 18),
                      label: Text(l.payScanQr),
                    ),
                  ],
                ),
                for (final (title, tiles) in sections) ...[
                  const SizedBox(height: 18),
                  SectionTitle(title),
                  const SizedBox(height: 10),
                  FrostedCard(
                    padding: const EdgeInsets.symmetric(vertical: 14, horizontal: 8),
                    child: _TileGrid(tiles: tiles),
                  ),
                ],
                const SizedBox(height: 18),
                SolidCard(
                  padding: const EdgeInsets.all(8),
                  child: Column(
                    children: [
                      BotTile(
                        key: const Key('pay-payments'),
                        icon: Icons.receipt_long_outlined,
                        title: l.paymentsTitle,
                        trailing: const Icon(Icons.chevron_right),
                        onTap: () => context.push('/payments'),
                      ),
                      BotTile(
                        key: const Key('pay-transfers'),
                        icon: Icons.swap_horiz,
                        title: l.transfersTitle,
                        trailing: const Icon(Icons.chevron_right),
                        onTap: () => context.push('/transfers'),
                      ),
                      BotTile(
                        key: const Key('pay-recipients'),
                        icon: Icons.people_outline,
                        title: l.recipientsTitle,
                        trailing: const Icon(Icons.chevron_right),
                        onTap: () => context.push('/recipients'),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

void _soon(BuildContext context) {
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(context.l10n.comingSoon)));
}

class _TileGrid extends StatelessWidget {
  const _TileGrid({required this.tiles});

  final List<_Tile> tiles;

  /// Two lines at most; one long word, like Mfanyabiashara, shrinks to fit
  /// rather than breaking.
  static Widget _label(String text, TextStyle? style) {
    final t = Text(text, textAlign: TextAlign.center, maxLines: 2, overflow: TextOverflow.ellipsis, style: style);
    return text.contains(' ') ? t : FittedBox(fit: BoxFit.scaleDown, child: t);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final bot = context.bot;
    (Color, Color) colors(_Tone t) => switch (t) {
      _Tone.ink => (theme.colorScheme.onSurface, theme.colorScheme.surface),
      _Tone.lilac => (bot.lilac.background, bot.lilac.foreground),
      _Tone.peach => (bot.peach.background, bot.peach.foreground),
      _Tone.sage => (bot.sage.background, bot.sage.foreground),
    };
    final rows = [for (var i = 0; i < tiles.length; i += 4) tiles.sublist(i, (i + 4).clamp(0, tiles.length))];
    return Column(
      children: [
        for (final (i, row) in rows.indexed) ...[
          if (i > 0) const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              for (var j = 0; j < 4; j++)
                Expanded(
                  child: j >= row.length
                      ? const SizedBox.shrink()
                      : Builder(
                          builder: (context) {
                            final t = row[j];
                            final (bg, fg) = colors(t.tone);
                            return InkWell(
                              key: Key('pay-tile-${t.id}'),
                              borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                              onTap: () => t.route == null ? _soon(context) : context.push(t.route!),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(horizontal: 2, vertical: 4),
                                child: Column(
                                  children: [
                                    Container(
                                      width: 48,
                                      height: 48,
                                      decoration: BoxDecoration(color: bg, borderRadius: BorderRadius.circular(12)),
                                      child: Icon(t.icon, color: fg, size: 22),
                                    ),
                                    const SizedBox(height: 7),
                                    _label(t.label, theme.textTheme.labelSmall?.copyWith(height: 1.2)),
                                  ],
                                ),
                              ),
                            );
                          },
                        ),
                ),
            ],
          ),
        ],
      ],
    );
  }
}

/// Shilling accounts that can pay out of the bank.
List<Account> payableAccounts(List<Account> all, {required bool tips}) => [
  for (final a in all)
    if (a.status != 'closed' && a.currency == 'TZS' && (tips ? tipsFee(a) : billFee(a)) != null) a,
];

/// A pay-from account picker, and what it holds.
class _PayFrom extends StatelessWidget {
  const _PayFrom({required this.accounts, required this.value, required this.onChanged});

  final List<Account> accounts;
  final String value;
  final ValueChanged<String>? onChanged;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return DropdownButtonFormField<String>(
      key: const Key('pay-from'),
      initialValue: value,
      isExpanded: true,
      decoration: InputDecoration(labelText: l.payFrom),
      items: [
        for (final a in accounts)
          DropdownMenuItem(
            value: a.id,
            child: Text(
              '${a.product.name} · ${a.accountNumber}'
              '${a.balance == null ? '' : ' · ${formatMoney(a.balance!, a.currency)}'}',
              overflow: TextOverflow.ellipsis,
            ),
          ),
      ],
      onChanged: onChanged == null ? null : (id) => id == null ? null : onChanged!(id),
    );
  }
}

/// A name the network confirmed: the green pill under the number.
class _Confirmed extends StatelessWidget {
  const _Confirmed(this.text, {super.key});

  final String text;

  @override
  Widget build(BuildContext context) {
    final sage = context.bot.sage;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      decoration: BoxDecoration(color: sage.background, borderRadius: BorderRadius.circular(BotTokens.radiusMd)),
      child: Row(
        children: [
          Icon(Icons.check, color: sage.foreground, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Text(text, style: Theme.of(context).textTheme.bodyMedium?.copyWith(color: sage.foreground)),
          ),
        ],
      ),
    );
  }
}

/// One payment being made: its idempotency key, made when the customer
/// first confirms and kept for every retry, and the confirm token for it.
class _Attempt {
  String? key;
  ({String key, String token})? confirmed;

  void reset() {
    key = null;
    confirmed = null;
  }
}

/// Asks with the amount, then the PIN or fingerprint, then [send]s, under a
/// key kept for retries: a payment that did go isn't made twice. Null when
/// the customer stops.
Future<T?> _pay<T>(
  BuildContext context,
  _Attempt attempt, {
  required String title,
  required int amount,
  required String currency,
  required List<(String, String)> rows,
  required String confirmLabel,
  String? note,
  required Future<T> Function(String key, String token) send,
}) async {
  if (attempt.key == null) {
    final ok = await showConfirmSheet(
      context,
      title: title,
      amount: amount,
      currency: currency,
      rows: rows,
      confirmLabel: confirmLabel,
      note: note,
    );
    if (!ok || !context.mounted) return null;
    attempt.key = newIdempotencyKey();
  }
  final key = attempt.key!;
  var token = attempt.confirmed?.key == key ? attempt.confirmed!.token : null;
  if (token == null) {
    token = await askToConfirm(context, title: context.l10n.payConfirmTitle);
    if (token == null || !context.mounted) return null;
    attempt.confirmed = (key: key, token: token);
  }
  try {
    return await send(key, token);
  } on ApiException catch (e) {
    if (e.code == 'confirm_required') attempt.confirmed = null; // too late, or used: ask again
    rethrow;
  }
}

/// The form fields a payment's errors may point at, and the rest.
({Map<String, String> fields, Object? other}) _split(AppLocalizations l, ApiException e, Set<String> fields) {
  final mine = {
    for (final MapEntry(:key, :value) in e.fields.entries)
      if (fields.contains(key)) key: serverFieldText(l, key, e.fieldCodes[key], value),
  };
  return (fields: mine, other: mine.isEmpty ? e : null);
}

/// A shilling amount field with the BOT keypad under it.
class _AmountField extends StatelessWidget {
  const _AmountField({
    required this.controller,
    required this.error,
    required this.onChanged,
    this.quick = const [1000000, 2000000, 5000000, 10000000],
    this.helper,
  });

  final TextEditingController controller;
  final String? error;
  final VoidCallback onChanged;
  final List<int> quick;
  final String? helper;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextFormField(
          key: const Key('amount'),
          controller: controller,
          decoration: InputDecoration(labelText: l.amountIn('TZS'), helperText: helper),
          style: Theme.of(context).textTheme.headlineMedium?.copyWith(fontWeight: FontWeight.w300),
          keyboardType: TextInputType.none,
          inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d,. ]'))],
          onChanged: (_) => onChanged(),
          validator: (v) {
            final minor = parseMoney(v ?? '', 'TZS');
            if (minor == null || minor <= 0) return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAmount;
            return error;
          },
        ),
        const SizedBox(height: 8),
        AmountKeypad(controller: controller, quickAmounts: quick, onChanged: (_) => onChanged()),
      ],
    );
  }
}

/// Sending outside BOT: to a phone wallet or another bank, over TIPS.
class TipsScreen extends ConsumerStatefulWidget {
  const TipsScreen({super.key, this.toBank = false});

  final bool toBank;

  @override
  ConsumerState<TipsScreen> createState() => _TipsScreenState();
}

class _TipsScreenState extends ConsumerState<TipsScreen> {
  final _form = GlobalKey<FormState>();
  final _number = TextEditingController();
  final _amount = TextEditingController();
  final _attempt = _Attempt();

  late bool _bank = widget.toBank;
  String? _institution;
  String? _fromId;
  TipsPayee? _payee;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;
  Payment? _result;

  @override
  void dispose() {
    _number.dispose();
    _amount.dispose();
    super.dispose();
  }

  /// Anything the customer changes is a new payment.
  void _changed([String? field]) => setState(() {
    _attempt.reset();
    _error = null;
    if (field != null) _fieldErrors = {..._fieldErrors}..remove(field);
  });

  void _numberChanged() => setState(() {
    _payee = null;
    _attempt.reset();
    _error = null;
    _fieldErrors = {..._fieldErrors}..remove('account');
  });

  String get _account {
    final digits = _number.text.replaceAll(RegExp(r'\D'), '');
    return _bank ? digits : '+255${digits.startsWith('0') ? digits.substring(1) : digits}';
  }

  Future<void> _lookup() async {
    if (_institution == null) {
      setState(() => _fieldErrors = {'institution': context.l10n.issueInstitution});
      return;
    }
    if (_number.text.trim().isEmpty) {
      setState(() => _fieldErrors = {'account': context.l10n.issueRequired});
      _form.currentState!.validate();
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final p = await ref.read(apiProvider).lookupTips(_institution!, _account);
      if (mounted) setState(() => _payee = p);
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(context.l10n, e, {'account', 'institution'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _send(Account from) async {
    final l = context.l10n;
    if (_busy) return;
    if (_payee == null) return _lookup();
    if (!_form.currentState!.validate()) return;
    final amount = parseMoney(_amount.text, 'TZS')!;
    final fee = tipsFee(from) ?? 0;
    final payee = _payee!;
    setState(() => _error = null);
    try {
      final p = await _pay(
        context,
        _attempt,
        title: l.tipsTitle,
        amount: amount,
        currency: 'TZS',
        rows: [
          (l.payeeLabel, '${payee.name} · ${payee.institutionName}'),
          (_bank ? l.accountNumberLabel : l.phoneNumber, payee.account),
          (l.fromAccount, '${from.product.name} · ${from.accountNumber}'),
          (l.fee, formatMoney(fee, 'TZS')),
          (l.total, formatMoney(amount + fee, 'TZS')),
        ],
        confirmLabel: l.sendToName(formatMoney(amount, 'TZS'), payee.name.split(' ').first),
        send: (key, token) {
          setState(() => _busy = true);
          return ref
              .read(apiProvider)
              .payTips(
                from.id,
                institution: payee.institution,
                account: payee.account,
                amount: amount,
                idempotencyKey: key,
                confirmToken: token,
              );
        },
      );
      if (p == null || !mounted) return;
      _refresh(ref, from.id);
      setState(() => _result = p);
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'amount', 'account'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
        if (s.fields.isNotEmpty) _attempt.reset();
      });
      _form.currentState?.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    if (_result != null) {
      return Scaffold(
        body: PaymentReceipt(payment: _result!, onDone: () => context.go('/pay')),
      );
    }
    final accounts = ref.watch(accountsProvider);
    final institutions = ref.watch(institutionsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.tipsTitle)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (all) {
          final usable = payableAccounts(all, tips: true);
          if (usable.isEmpty) return _NoAccount(text: l.noPayAccount);
          if (_fromId == null || !usable.any((a) => a.id == _fromId)) _fromId = usable.first.id;
          final from = usable.firstWhere((a) => a.id == _fromId);
          final fee = tipsFee(from) ?? 0;
          final list = (institutions.value ?? const <Institution>[]).where((i) => i.isWallet != _bank).toList();
          final amount = parseMoney(_amount.text, 'TZS') ?? 0;
          return Form(
            key: _form,
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                children: [
                  SegmentedButton<bool>(
                    segments: [
                      ButtonSegment(value: false, label: Text(l.tipsWallet, key: const Key('tips-wallet'))),
                      ButtonSegment(value: true, label: Text(l.tipsBank, key: const Key('tips-bank'))),
                    ],
                    selected: {_bank},
                    showSelectedIcon: false,
                    onSelectionChanged: _busy
                        ? null
                        : (s) => setState(() {
                            _bank = s.single;
                            _institution = null;
                            _payee = null;
                            _number.clear();
                            _attempt.reset();
                            _fieldErrors = {};
                            _error = null;
                          }),
                  ),
                  const SizedBox(height: 18),
                  Text(_bank ? l.tipsBankLabel : l.tipsWalletLabel, style: Theme.of(context).textTheme.labelLarge),
                  const SizedBox(height: 8),
                  if (institutions.hasError)
                    ErrorPanel(error: institutions.error!, onRetry: () => ref.invalidate(institutionsProvider))
                  else if (institutions.isLoading)
                    const Center(child: CircularProgressIndicator())
                  else
                    Wrap(
                      spacing: 8,
                      runSpacing: 8,
                      children: [
                        for (final i in list)
                          ChoiceChip(
                            key: Key('inst-${i.code}'),
                            label: Text(i.name),
                            selected: _institution == i.code,
                            onSelected: _busy
                                ? null
                                : (_) => setState(() {
                                    _institution = i.code;
                                    _payee = null;
                                    _attempt.reset();
                                    _fieldErrors = {..._fieldErrors}..remove('institution');
                                  }),
                          ),
                      ],
                    ),
                  if (_fieldErrors['institution'] != null)
                    Padding(
                      padding: const EdgeInsets.only(top: 6, left: 4),
                      child: Text(
                        _fieldErrors['institution']!,
                        style: TextStyle(color: Theme.of(context).colorScheme.error),
                      ),
                    ),
                  const SizedBox(height: 18),
                  TextFormField(
                    key: const Key('tips-account'),
                    controller: _number,
                    decoration: InputDecoration(
                      labelText: _bank ? l.accountNumberLabel : l.phoneNumber,
                      prefixText: _bank ? null : '+255 ',
                      suffixIcon: _payee == null
                          ? TextButton(
                              key: const Key('check-name'),
                              onPressed: _busy ? null : _lookup,
                              child: Text(l.checkName),
                            )
                          : null,
                    ),
                    keyboardType: TextInputType.phone,
                    inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d ]'))],
                    onChanged: (_) => _numberChanged(),
                    onFieldSubmitted: (_) => _lookup(),
                    validator: (_) => _fieldErrors['account'],
                  ),
                  if (_payee != null) ...[
                    const SizedBox(height: 10),
                    _Confirmed(l.nameConfirmed(_payee!.name), key: const Key('payee-name')),
                  ],
                  const SizedBox(height: 18),
                  _PayFrom(
                    accounts: usable,
                    value: from.id,
                    onChanged: _busy
                        ? null
                        : (id) => setState(() {
                            _fromId = id;
                            _attempt.reset();
                          }),
                  ),
                  const SizedBox(height: 16),
                  _AmountField(controller: _amount, error: _fieldErrors['amount'], onChanged: () => _changed('amount')),
                  const SizedBox(height: 10),
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          l.charge(formatMoney(fee, 'TZS')),
                          key: const Key('tips-fee'),
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ),
                      const SizedBox(width: 8),
                      Flexible(
                        child: Text(
                          l.arrivesInSeconds,
                          textAlign: TextAlign.end,
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ),
                    ],
                  ),
                  if (_error != null) ...[
                    const SizedBox(height: 12),
                    NoticeCard(key: const Key('pay-error'), text: errorText(l, _error!)),
                  ],
                  const SizedBox(height: 18),
                  BusyButton(
                    key: const Key('tips-send'),
                    label: _payee == null
                        ? l.checkName
                        : l.sendToName(formatMoney(amount, 'TZS'), _payee!.name.split(' ').first),
                    busy: _busy,
                    onPressed: () => _send(from),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}

/// After money moves: balances and the history are out of date.
void _refresh(WidgetRef ref, String accountId) {
  ref.invalidate(accountsProvider);
  ref.invalidate(accountProvider(accountId));
  ref.invalidate(recentActivityProvider);
  ref.invalidate(limitsProvider(accountId));
}

class _NoAccount extends StatelessWidget {
  const _NoAccount({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Text(text, textAlign: TextAlign.center),
    ),
  );
}

/// A control number, in threes: 991 234 567 890.
class _ControlNumberFormatter extends TextInputFormatter {
  @override
  TextEditingValue formatEditUpdate(TextEditingValue oldValue, TextEditingValue newValue) {
    final digits = newValue.text.replaceAll(RegExp(r'\D'), '');
    final cut = digits.length > 12 ? digits.substring(0, 12) : digits;
    final b = StringBuffer();
    for (var i = 0; i < cut.length; i++) {
      if (i > 0 && i % 3 == 0) b.write(' ');
      b.write(cut[i]);
    }
    final text = b.toString();
    return TextEditingValue(
      text: text,
      selection: TextSelection.collapsed(offset: text.length),
    );
  }
}

/// A government bill, by its GePG control number.
class GepgScreen extends ConsumerStatefulWidget {
  const GepgScreen({super.key, this.controlNumber});

  final String? controlNumber;

  @override
  ConsumerState<GepgScreen> createState() => _GepgScreenState();
}

class _GepgScreenState extends ConsumerState<GepgScreen> {
  final _form = GlobalKey<FormState>();
  final _control = TextEditingController();
  final _amount = TextEditingController();
  final _attempt = _Attempt();

  GepgBill? _bill;
  String? _fromId;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;
  Payment? _result;

  @override
  void initState() {
    super.initState();
    if (widget.controlNumber != null) {
      _control.value = _ControlNumberFormatter().formatEditUpdate(
        TextEditingValue.empty,
        TextEditingValue(text: widget.controlNumber!),
      );
      WidgetsBinding.instance.addPostFrameCallback((_) => _find());
    }
  }

  @override
  void dispose() {
    _control.dispose();
    _amount.dispose();
    super.dispose();
  }

  String get _digits => _control.text.replaceAll(' ', '');

  Future<void> _find() async {
    final l = context.l10n;
    if (!RegExp(r'^99\d{10}$').hasMatch(_digits)) {
      setState(() => _fieldErrors = {'control_number': l.issueControlNumber});
      _form.currentState!.validate();
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
      _fieldErrors = {};
    });
    try {
      final b = await ref.read(apiProvider).gepgBill(_digits);
      if (!mounted) return;
      setState(() {
        _bill = b;
        _amount.text = keypadText(b.due, b.currency);
      });
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'control_number'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _payBill(Account from) async {
    final l = context.l10n;
    final b = _bill;
    if (_busy || b == null) return;
    if (!_form.currentState!.validate()) return;
    final amount = b.exact ? b.due : parseMoney(_amount.text, 'TZS')!;
    final fee = billFee(from) ?? 0;
    setState(() => _error = null);
    try {
      final p = await _pay(
        context,
        _attempt,
        title: l.gepgTitle,
        amount: amount,
        currency: 'TZS',
        rows: [
          (l.payeeLabel, b.institution),
          (l.controlNumber, b.controlNumber),
          (l.fromAccount, '${from.product.name} · ${from.accountNumber}'),
          (l.bankCharge, formatMoney(fee, 'TZS')),
          (l.total, formatMoney(amount + fee, 'TZS')),
        ],
        confirmLabel: l.payAmount(formatMoney(amount, 'TZS')),
        send: (key, token) {
          setState(() => _busy = true);
          return ref
              .read(apiProvider)
              .payBill(
                from.id,
                controlNumber: b.controlNumber,
                amount: b.exact ? 0 : amount,
                idempotencyKey: key,
                confirmToken: token,
              );
        },
      );
      if (p == null || !mounted) return;
      _refresh(ref, from.id);
      setState(() => _result = p);
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'amount', 'control_number'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
        if (s.fields.isNotEmpty) _attempt.reset();
      });
      _form.currentState?.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    if (_result != null) {
      return Scaffold(
        body: PaymentReceipt(payment: _result!, onDone: () => context.go('/pay')),
      );
    }
    final accounts = ref.watch(accountsProvider);
    final b = _bill;
    final day = DateFormat.yMMMd(Localizations.localeOf(context).toLanguageTag());
    return Scaffold(
      appBar: AppBar(title: Text(l.gepgTitle)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (all) {
          final usable = payableAccounts(all, tips: false);
          if (usable.isEmpty) return _NoAccount(text: l.noPayAccount);
          if (_fromId == null || !usable.any((a) => a.id == _fromId)) _fromId = usable.first.id;
          final from = usable.firstWhere((a) => a.id == _fromId);
          final fee = billFee(from) ?? 0;
          final pill = b == null
              ? null
              : switch (b.status) {
                  'paid' => StatusPill(l.billStatusPaid, tone: PillTone.lilac),
                  'expired' => StatusPill(l.billStatusExpired, tone: PillTone.overdue),
                  _ => StatusPill(l.billFound),
                };
          return Form(
            key: _form,
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                children: [
                  TextFormField(
                    key: const Key('control-number'),
                    controller: _control,
                    decoration: InputDecoration(
                      labelText: l.controlNumber,
                      helperText: l.controlNumberHelp,
                      suffixIcon: pill == null ? null : Padding(padding: const EdgeInsets.all(10), child: pill),
                    ),
                    style: theme.textTheme.titleLarge?.copyWith(letterSpacing: 0.8),
                    keyboardType: TextInputType.number,
                    inputFormatters: [_ControlNumberFormatter()],
                    onChanged: (_) => setState(() {
                      _bill = null;
                      _attempt.reset();
                      _error = null;
                      _fieldErrors = {};
                    }),
                    onFieldSubmitted: (_) => _find(),
                    validator: (_) => _fieldErrors['control_number'],
                  ),
                  if (b != null) ...[
                    const SizedBox(height: 18),
                    FrostedCard(
                      key: const Key('bill-card'),
                      padding: const EdgeInsets.all(20),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Container(
                                width: 44,
                                height: 44,
                                decoration: BoxDecoration(
                                  color: theme.colorScheme.onSurface,
                                  borderRadius: BorderRadius.circular(12),
                                ),
                                child: Icon(Icons.account_balance, color: theme.colorScheme.surface),
                              ),
                              const SizedBox(width: 12),
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(b.description, style: theme.textTheme.titleSmall),
                                    Text(b.institution, style: theme.textTheme.bodySmall),
                                  ],
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 16),
                          Text(l.amountDue, style: theme.textTheme.bodySmall),
                          FittedBox(fit: BoxFit.scaleDown, child: BigAmount(b.due, b.currency)),
                          const SizedBox(height: 14),
                          ValueRow(label: l.payer, value: b.payer),
                          ValueRow(label: l.payBy, value: day.format(b.payBy)),
                          ValueRow(label: l.paymentType, value: b.exact ? l.exactOnly : l.partsAllowed),
                          ValueRow(
                            label: l.bankCharge,
                            value: formatMoney(fee, 'TZS'),
                            valueKey: const Key('bill-fee'),
                          ),
                        ],
                      ),
                    ),
                    if (b.open) ...[
                      const SizedBox(height: 16),
                      _PayFrom(
                        accounts: usable,
                        value: from.id,
                        onChanged: _busy
                            ? null
                            : (id) => setState(() {
                                _fromId = id;
                                _attempt.reset();
                              }),
                      ),
                      if (!b.exact) ...[
                        const SizedBox(height: 16),
                        _AmountField(
                          controller: _amount,
                          error: _fieldErrors['amount'],
                          quick: const [],
                          helper: l.amountToPay,
                          onChanged: () => setState(() {
                            _attempt.reset();
                            _fieldErrors = {..._fieldErrors}..remove('amount');
                          }),
                        ),
                      ],
                    ],
                  ],
                  if (_error != null) ...[
                    const SizedBox(height: 12),
                    NoticeCard(key: const Key('pay-error'), text: errorText(l, _error!)),
                  ],
                  const SizedBox(height: 18),
                  if (b == null)
                    BusyButton(key: const Key('find-bill-button'), label: l.findBill, busy: _busy, onPressed: _find)
                  else if (b.open) ...[
                    Text(l.gepgReceiptNote, textAlign: TextAlign.center, style: theme.textTheme.bodySmall),
                    const SizedBox(height: 10),
                    BusyButton(
                      key: const Key('pay-bill'),
                      label: l.payAmount(formatMoney(b.exact ? b.due : parseMoney(_amount.text, 'TZS') ?? 0, 'TZS')),
                      busy: _busy,
                      onPressed: () => _payBill(from),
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

/// The billers of one kind: water, TV, airtime, schools, insurance.
class BillersScreen extends ConsumerWidget {
  const BillersScreen({super.key, required this.category});

  final String category;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final billers = ref.watch(billersProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.billsTitle)),
      body: AsyncView(
        value: billers,
        onRetry: () => ref.invalidate(billersProvider),
        data: (all) {
          final list = all.where((b) => b.category == category).toList();
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
              children: [
                SectionTitle(l.chooseBiller),
                const SizedBox(height: 10),
                SolidCard(
                  padding: const EdgeInsets.all(8),
                  child: Column(
                    children: [
                      for (final b in list)
                        BotTile(
                          key: Key('biller-${b.code}'),
                          leading: Initials(b.name, size: 40),
                          title: b.name,
                          subtitle: b.refLabelIn(Localizations.localeOf(context).languageCode),
                          trailing: const Icon(Icons.chevron_right),
                          onTap: () => context.push('/pay/bill/${b.code}'),
                        ),
                    ],
                  ),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}

/// Paying a biller: its reference, the name behind it, and the amount.
class BillPayScreen extends ConsumerStatefulWidget {
  const BillPayScreen({super.key, required this.code, this.reference, this.amount});

  final String code;

  /// From a merchant's QR code: who, looked up at once, and a set amount
  /// in minor units the customer can't change.
  final String? reference;
  final int? amount;

  @override
  ConsumerState<BillPayScreen> createState() => _BillPayScreenState();
}

class _BillPayScreenState extends ConsumerState<BillPayScreen> {
  final _form = GlobalKey<FormState>();
  final _reference = TextEditingController();
  final _amount = TextEditingController();
  final _attempt = _Attempt();

  BillPayee? _payee;
  String? _fromId;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;
  Payment? _result;

  @override
  void initState() {
    super.initState();
    if (widget.amount != null) _amount.text = '${widget.amount! ~/ 100}';
    if (widget.reference != null) {
      _reference.text = widget.reference!;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _lookup(widget.code);
      });
    }
  }

  @override
  void dispose() {
    _reference.dispose();
    _amount.dispose();
    super.dispose();
  }

  Future<void> _lookup(String code) async {
    if (_reference.text.trim().isEmpty) {
      setState(() => _fieldErrors = {'reference': context.l10n.issueRequired});
      _form.currentState!.validate();
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final p = await ref.read(apiProvider).lookupBiller(code, _reference.text.trim());
      if (mounted) setState(() => _payee = p);
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(context.l10n, e, {'reference'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _payIt(Biller b, Account from) async {
    final l = context.l10n;
    if (_busy) return;
    if (_payee == null) return _lookup(b.code);
    if (!_form.currentState!.validate()) return;
    final amount = parseMoney(_amount.text, 'TZS')!;
    final fee = billFee(from) ?? 0;
    final payee = _payee!;
    final language = Localizations.localeOf(context).languageCode;
    setState(() => _error = null);
    try {
      final p = await _pay(
        context,
        _attempt,
        title: b.name,
        amount: amount,
        currency: 'TZS',
        rows: [
          (l.payeeLabel, payee.name),
          (b.refLabelIn(language), payee.reference),
          (l.fromAccount, '${from.product.name} · ${from.accountNumber}'),
          (l.fee, formatMoney(fee, 'TZS')),
          (l.total, formatMoney(amount + fee, 'TZS')),
        ],
        confirmLabel: l.payAmount(formatMoney(amount, 'TZS')),
        send: (key, token) {
          setState(() => _busy = true);
          return ref
              .read(apiProvider)
              .payBill(
                from.id,
                biller: b.code,
                reference: payee.reference,
                amount: amount,
                idempotencyKey: key,
                confirmToken: token,
              );
        },
      );
      if (p == null || !mounted) return;
      _refresh(ref, from.id);
      setState(() => _result = p);
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'amount', 'reference'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
        if (s.fields.isNotEmpty) _attempt.reset();
      });
      _form.currentState?.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    if (_result != null) {
      return Scaffold(
        body: PaymentReceipt(payment: _result!, onDone: () => context.go('/pay')),
      );
    }
    final billers = ref.watch(billersProvider);
    final accounts = ref.watch(accountsProvider);
    final language = Localizations.localeOf(context).languageCode;
    final biller = billers.value?.where((b) => b.code == widget.code).firstOrNull;
    return Scaffold(
      appBar: AppBar(title: Text(biller?.name ?? l.billsTitle)),
      body: AsyncView(
        value: billers,
        onRetry: () => ref.invalidate(billersProvider),
        data: (_) => biller == null
            ? _NoAccount(text: l.chooseBiller)
            : AsyncView(
                value: accounts,
                onRetry: () => ref.invalidate(accountsProvider),
                data: (all) {
                  final b = biller;
                  final usable = payableAccounts(all, tips: false);
                  if (usable.isEmpty) return _NoAccount(text: l.noPayAccount);
                  if (_fromId == null || !usable.any((a) => a.id == _fromId)) _fromId = usable.first.id;
                  final from = usable.firstWhere((a) => a.id == _fromId);
                  final fee = billFee(from) ?? 0;
                  final amount = parseMoney(_amount.text, 'TZS') ?? 0;
                  return Form(
                    key: _form,
                    child: FormWidth(
                      child: ListView(
                        padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                        children: [
                          TextFormField(
                            key: const Key('bill-reference'),
                            controller: _reference,
                            // From a merchant's code: that merchant, not another.
                            readOnly: widget.reference != null,
                            decoration: InputDecoration(
                              labelText: b.refLabelIn(language),
                              prefixText: b.category == 'airtime' ? '+255 ' : null,
                              suffixIcon: _payee == null
                                  ? TextButton(
                                      key: const Key('check-name'),
                                      onPressed: _busy ? null : () => _lookup(b.code),
                                      child: Text(l.checkName),
                                    )
                                  : null,
                            ),
                            keyboardType: b.category == 'school' || b.category == 'insurance'
                                ? TextInputType.text
                                : TextInputType.number,
                            textCapitalization: TextCapitalization.characters,
                            onChanged: (_) => setState(() {
                              _payee = null;
                              _attempt.reset();
                              _error = null;
                              _fieldErrors = {..._fieldErrors}..remove('reference');
                            }),
                            onFieldSubmitted: (_) => _lookup(b.code),
                            validator: (_) => _fieldErrors['reference'],
                          ),
                          if (_payee != null) ...[
                            const SizedBox(height: 10),
                            _Confirmed(l.payeeConfirmed(_payee!.name, b.name), key: const Key('payee-name')),
                          ],
                          const SizedBox(height: 18),
                          _PayFrom(
                            accounts: usable,
                            value: from.id,
                            onChanged: _busy
                                ? null
                                : (id) => setState(() {
                                    _fromId = id;
                                    _attempt.reset();
                                  }),
                          ),
                          const SizedBox(height: 16),
                          if (widget.amount != null)
                            BotTile(
                              key: const Key('bill-amount-fixed'),
                              icon: Icons.lock_outline,
                              title: formatMoney(widget.amount!, 'TZS'),
                              subtitle: l.billAmountFixed,
                            )
                          else
                            _AmountField(
                              controller: _amount,
                              error: _fieldErrors['amount'],
                              helper: l.billAmountRange(
                                formatMoney(b.minAmount, 'TZS'),
                                formatMoney(b.maxAmount, 'TZS'),
                              ),
                              quick: b.category == 'airtime'
                                  ? const [100000, 200000, 500000, 1000000]
                                  : const [1000000, 2000000, 5000000, 10000000],
                              onChanged: () => setState(() {
                                _attempt.reset();
                                _fieldErrors = {..._fieldErrors}..remove('amount');
                              }),
                            ),
                          const SizedBox(height: 10),
                          Text(
                            l.charge(formatMoney(fee, 'TZS')),
                            key: const Key('bill-fee'),
                            style: Theme.of(context).textTheme.bodySmall,
                          ),
                          if (_error != null) ...[
                            const SizedBox(height: 12),
                            NoticeCard(key: const Key('pay-error'), text: errorText(l, _error!)),
                          ],
                          const SizedBox(height: 18),
                          BusyButton(
                            key: const Key('pay-biller'),
                            label: _payee == null ? l.checkName : l.payAmount(formatMoney(amount, 'TZS')),
                            busy: _busy,
                            onPressed: () => _payIt(b, from),
                          ),
                        ],
                      ),
                    ),
                  );
                },
              ),
      ),
    );
  }
}

/// A payment's status, in words.
String paymentStatusText(AppLocalizations l, PaymentStatus s) => switch (s) {
  PaymentStatus.sent => l.statusSent,
  PaymentStatus.refunded => l.statusRefunded,
  PaymentStatus.failed => l.statusFailed,
  PaymentStatus.unknown => '',
  _ => l.statusOnItsWay,
};

/// A token in fours, as meters show it: 1234 5678 9012 3456 7890.
String tokenGroups(String t) =>
    [for (var i = 0; i < t.length; i += 4) t.substring(i, (i + 4).clamp(0, t.length))].join(' ');

/// A payment's receipt: after paying, and from the list of payments.
class PaymentReceipt extends StatelessWidget {
  const PaymentReceipt({super.key, required this.payment, required this.onDone, this.showList = true});

  final Payment payment;
  final VoidCallback onDone;
  final bool showList;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final p = payment;
    final amount = formatMoney(p.amount, p.currency);
    final (icon, color, title, body) = switch (p.status) {
      PaymentStatus.sent => (Icons.check, brandGreen, l.paymentSentTitle, l.paymentSentBody(amount, p.payee)),
      PaymentStatus.refunded => (
        Icons.undo,
        theme.colorScheme.error,
        l.paymentRefundedTitle,
        p.fee > 0 ? l.paymentRefundedBody(p.targetName) : l.paymentRefundedBodyNoFee(p.targetName),
      ),
      PaymentStatus.failed => (Icons.close, theme.colorScheme.error, l.paymentFailedTitle, l.paymentFailedBody),
      _ => (Icons.schedule, brandGold, l.paymentPendingTitle, l.paymentPendingBody(p.payee)),
    };
    final to = switch (p.kind) {
      PaymentKind.tips => '${p.payeeName} · ${p.targetName} ${p.reference}',
      PaymentKind.gepg => '${p.targetName} · ${p.target}',
      PaymentKind.biller => '${p.targetName} · ${p.reference}',
    };
    return KeyedSubtree(
      key: const Key('payment-result'),
      child: ReceiptView(
        title: title,
        body: body,
        icon: icon,
        iconColor: color,
        amount: p.amount,
        currency: p.currency,
        reference: p.receipt.isNotEmpty ? p.receipt : p.id,
        rows: [
          ValueRow(label: l.payeeLabel, value: to),
          if (p.kind == PaymentKind.gepg && p.description.isNotEmpty) ValueRow(label: '', value: p.description),
          if (p.fromAccountNumber.isNotEmpty) ValueRow(label: l.fromAccount, value: p.fromAccountNumber),
          ValueRow(label: l.fee, value: formatMoney(p.fee, p.currency), valueKey: const Key('result-fee')),
          ValueRow(label: l.total, value: formatMoney(p.total, p.currency), strong: true),
          if (p.token.isNotEmpty) ...[
            const Divider(height: 20),
            Align(
              alignment: Alignment.centerLeft,
              child: Text(l.lukuToken, style: theme.textTheme.bodySmall),
            ),
            const SizedBox(height: 4),
            Row(
              children: [
                Expanded(
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    alignment: Alignment.centerLeft,
                    child: Text(
                      tokenGroups(p.token),
                      key: const Key('luku-token'),
                      maxLines: 1,
                      style: theme.textTheme.titleLarge?.copyWith(letterSpacing: 1, fontWeight: FontWeight.w600),
                    ),
                  ),
                ),
                IconButton(
                  key: const Key('copy-token'),
                  tooltip: l.copyToken,
                  icon: const Icon(Icons.copy, size: 20),
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: p.token));
                    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l.tokenCopied)));
                  },
                ),
              ],
            ),
          ],
        ],
        doneKey: const Key('done'),
        onDone: onDone,
        onShare: () => SharePlus.instance.share(
          ShareParams(
            text: l.sharePaymentText(
              amount,
              p.payee,
              paymentStatusText(l, p.status),
              p.receipt.isNotEmpty ? p.receipt : p.id,
            ),
          ),
        ),
        more: [
          if (showList) ...[
            const SizedBox(height: 8),
            TextButton(onPressed: () => context.pushReplacement('/payments'), child: Text(l.viewPayments)),
          ],
        ],
      ),
    );
  }
}

/// The customer's payments out of the bank, newest first, a page at a time.
class PaymentsScreen extends ConsumerStatefulWidget {
  const PaymentsScreen({super.key});

  @override
  ConsumerState<PaymentsScreen> createState() => _PaymentsScreenState();
}

class _PaymentsScreenState extends ConsumerState<PaymentsScreen> {
  final _items = <Payment>[];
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
      final page = await ref.read(apiProvider).payments(cursor: _cursor);
      if (!mounted) return;
      setState(() {
        _items.addAll(page.payments);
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
      appBar: AppBar(title: Text(l.paymentsTitle)),
      body: RefreshIndicator(
        onRefresh: _reload,
        child: FormWidth(
          child: ListView.builder(
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsets.only(bottom: 24),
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
                        ? Padding(padding: const EdgeInsets.all(24), child: Text(l.noPayments))
                        : _done
                        ? const SizedBox.shrink()
                        : OutlinedButton(key: const Key('load-more'), onPressed: _loadMore, child: Text(l.loadMore)),
                  ),
                );
              }
              final p = _items[i];
              final icon = switch (p.kind) {
                PaymentKind.tips => Icons.north_east,
                PaymentKind.gepg => Icons.account_balance,
                PaymentKind.biller => Icons.receipt_long_outlined,
              };
              final back = p.status == PaymentStatus.refunded || p.status == PaymentStatus.failed;
              return InkWell(
                key: Key('payment-${p.id}'),
                onTap: () => context.push('/payments/${p.id}'),
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(20, 10, 20, 10),
                  child: Row(
                    children: [
                      Container(
                        width: 40,
                        height: 40,
                        decoration: BoxDecoration(
                          color: theme.cardTheme.color,
                          borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                        ),
                        child: Icon(icon, size: 18),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(p.payee, style: theme.textTheme.titleSmall),
                            Text(
                              [
                                dateFormat.format(p.createdAt.toLocal()),
                                if (p.kind == PaymentKind.tips) p.targetName,
                                if (p.fee > 0) l.feeAmount(formatMoney(p.fee, p.currency)),
                              ].join(' · '),
                              style: theme.textTheme.bodySmall,
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(width: 8),
                      Column(
                        crossAxisAlignment: CrossAxisAlignment.end,
                        children: [
                          Text(
                            '−${formatMoney(p.amount, p.currency)}',
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w600,
                              decoration: back ? TextDecoration.lineThrough : null,
                            ),
                          ),
                          if (p.status != PaymentStatus.sent) ...[
                            const SizedBox(height: 4),
                            StatusPill(paymentStatusText(l, p.status), tone: back ? PillTone.overdue : PillTone.peach),
                          ],
                        ],
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }
}

/// One payment's receipt, opened from the list or the inbox.
class PaymentReceiptScreen extends ConsumerWidget {
  const PaymentReceiptScreen({super.key, required this.id});

  final String id;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final payment = ref.watch(paymentProvider(id));
    return Scaffold(
      appBar: AppBar(backgroundColor: Colors.transparent, surfaceTintColor: Colors.transparent),
      extendBodyBehindAppBar: true,
      body: AsyncView(
        value: payment,
        onRetry: () => ref.invalidate(paymentProvider(id)),
        data: (p) => PaymentReceipt(
          payment: p,
          showList: false,
          onDone: () => context.canPop() ? context.pop() : context.go('/pay'),
        ),
      ),
    );
  }
}

/// An account's daily limits, one per way of paying, each up to the
/// product's. Lowering one saves at once; raising one asks for the PIN.
class LimitsScreen extends ConsumerStatefulWidget {
  const LimitsScreen({super.key, this.accountId});

  final String? accountId;

  @override
  ConsumerState<LimitsScreen> createState() => _LimitsScreenState();
}

class _LimitsScreenState extends ConsumerState<LimitsScreen> {
  String? _accountId;

  /// What the customer has moved each slider to, before saving.
  final _draft = <LimitChannel, int>{};
  LimitChannel? _saving;
  Object? _error;

  Future<void> _save(String accountId, DailyLimit current, int value) async {
    final l = context.l10n;
    setState(() => _error = null);
    String? token;
    if (value > current.limit) {
      token = await askToConfirm(context, title: l.raiseLimitTitle);
      if (token == null || !mounted) return;
    }
    setState(() => _saving = current.channel);
    try {
      await ref.read(apiProvider).setLimit(accountId, current.channel, value, confirmToken: token);
      if (!mounted) return;
      _draft.remove(current.channel);
      ref.invalidate(limitsProvider(accountId));
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l.limitSaved)));
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _saving = null);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final accounts = ref.watch(accountsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.limitsTitle)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (all) {
          final open = all.where((a) => a.status != 'closed').toList();
          if (open.isEmpty) return _NoAccount(text: l.noPayAccount);
          _accountId ??= widget.accountId;
          if (_accountId == null || !open.any((a) => a.id == _accountId)) _accountId = open.first.id;
          final account = open.firstWhere((a) => a.id == _accountId);
          final limits = ref.watch(limitsProvider(account.id));
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
              children: [
                Text(l.limitsIntro, style: theme.textTheme.bodyMedium),
                const SizedBox(height: 16),
                DropdownButtonFormField<String>(
                  key: const Key('limits-account'),
                  initialValue: account.id,
                  isExpanded: true,
                  decoration: InputDecoration(labelText: l.limitAccount),
                  items: [
                    for (final a in open)
                      DropdownMenuItem(
                        value: a.id,
                        child: Text('${a.product.name} · ${a.accountNumber}', overflow: TextOverflow.ellipsis),
                      ),
                  ],
                  onChanged: _saving != null
                      ? null
                      : (id) => setState(() {
                          _accountId = id;
                          _draft.clear();
                          _error = null;
                        }),
                ),
                if (_error != null) ...[
                  const SizedBox(height: 12),
                  NoticeCard(key: const Key('limits-error'), text: errorText(l, _error!)),
                ],
                const SizedBox(height: 16),
                AsyncView(
                  value: limits,
                  onRetry: () => ref.invalidate(limitsProvider(account.id)),
                  data: (list) => Column(children: [for (final d in list) _limitCard(context, account, d)]),
                ),
              ],
            ),
          );
        },
      ),
    );
  }

  Widget _limitCard(BuildContext context, Account account, DailyLimit d) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final ccy = account.currency;
    // Steps of a tenth of the most, in whole units of 1,000.
    final unit = ccy == 'TZS' ? 100000 : 1000;
    final value = _draft[d.channel] ?? d.limit;
    final changed = value != d.limit;
    final title = switch (d.channel) {
      LimitChannel.transfer => l.limitTransfer,
      LimitChannel.tips => l.limitTips,
      LimitChannel.bill => l.limitBill,
      LimitChannel.cash => l.limitCash,
      LimitChannel.card => l.limitCard,
    };
    final steps = d.max ~/ unit;
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: SolidCard(
        key: Key('limit-${d.channel.wire}'),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(child: Text(title, style: theme.textTheme.titleSmall)),
                Text(
                  formatMoney(value, ccy),
                  key: Key('limit-value-${d.channel.wire}'),
                  style: theme.textTheme.titleSmall?.copyWith(fontWeight: FontWeight.w600),
                ),
              ],
            ),
            Slider(
              key: Key('limit-slider-${d.channel.wire}'),
              value: value.clamp(0, d.max).toDouble(),
              max: d.max.toDouble(),
              divisions: steps > 0 && steps <= 1000 ? steps : null,
              label: formatMoney(value, ccy),
              onChanged: _saving != null
                  ? null
                  : (v) => setState(() {
                      // Whole thousands; the last step reaches the most.
                      final r = (v / unit).round() * unit;
                      _draft[d.channel] = d.max - v < unit ? d.max : r;
                      _error = null;
                    }),
            ),
            Row(
              children: [
                Expanded(
                  child: Text(
                    l.limitUsedToday(formatMoney(d.used, ccy), formatMoney(d.limit, ccy)),
                    style: theme.textTheme.bodySmall,
                  ),
                ),
                Text(l.limitMax(formatMoney(d.max, ccy)), style: theme.textTheme.bodySmall),
              ],
            ),
            if (changed) ...[
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerRight,
                child: FilledButton(
                  key: Key('limit-save-${d.channel.wire}'),
                  onPressed: _saving != null ? null : () => _save(account.id, d, value),
                  child: _saving == d.channel
                      ? const SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2))
                      : Text(l.saveLimit),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}
