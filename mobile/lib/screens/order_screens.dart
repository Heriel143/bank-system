part of 'pay_screens.dart';

// Standing orders: the list, setting one up, and one with its payments.
// Setting one up asks the network who is paid, like a payment does, then
// the PIN once, for every payment to come.

/// The 25th, or 25 in Swahili.
String _dayOfMonth(BuildContext context, int d) {
  if (Localizations.localeOf(context).languageCode != 'en') return '$d';
  final suffix = (d >= 11 && d <= 13)
      ? 'th'
      : switch (d % 10) {
          1 => 'st',
          2 => 'nd',
          3 => 'rd',
          _ => 'th',
        };
  return '$d$suffix';
}

/// Monday for 1, Sunday for 7, in the app's language.
String _weekday(BuildContext context, int day, {bool short = false}) {
  final locale = Localizations.localeOf(context).toLanguageTag();
  final d = DateTime(2024, 1, day); // 1 January 2024 was a Monday
  return (short ? DateFormat.E(locale) : DateFormat.EEEE(locale)).format(d);
}

/// The first date on or after [start] that a schedule pays: the server's
/// nextDue, for what the form says before it's saved.
DateTime firstRun({required bool monthly, required int day, required DateTime start}) {
  final from = DateTime(start.year, start.month, start.day);
  if (monthly) {
    final here = DateTime(from.year, from.month, day);
    return here.isBefore(from) ? DateTime(from.year, from.month + 1, day) : here;
  }
  return from.add(Duration(days: (day - from.weekday + 7) % 7));
}

String _orderDate(BuildContext context, DateTime d) =>
    DateFormat.yMMMd(Localizations.localeOf(context).toLanguageTag()).format(d);

/// Every month on the 25th, from 25 Dec 2026, until 25 Dec 2027.
String orderSchedule(BuildContext context, {required bool monthly, required int day, DateTime? from, DateTime? until}) {
  final l = context.l10n;
  final parts = [
    monthly ? l.orderEveryMonth(_dayOfMonth(context, day)) : l.orderEveryWeek(_weekday(context, day)),
    if (from != null) l.orderFrom(_orderDate(context, from)),
    if (until != null) l.orderUntilDate(_orderDate(context, until)),
  ];
  return parts.join(', ');
}

StatusPill _orderPill(AppLocalizations l, OrderStatus s) => switch (s) {
  OrderStatus.active => StatusPill(l.orderStatusActive),
  OrderStatus.paused => StatusPill(l.orderStatusPaused, tone: PillTone.peach),
  OrderStatus.ended => StatusPill(l.orderStatusEnded, tone: PillTone.lilac),
  OrderStatus.cancelled => StatusPill(l.orderStatusCancelled, tone: PillTone.lilac),
};

class StandingOrdersScreen extends ConsumerWidget {
  const StandingOrdersScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final orders = ref.watch(standingOrdersProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.ordersTitle)),
      floatingActionButton: FloatingActionButton.extended(
        key: const Key('order-new'),
        onPressed: () => context.push('/standing-orders/new'),
        icon: const Icon(Icons.add),
        label: Text(l.ordersNew),
      ),
      body: AsyncView(
        value: orders,
        onRetry: () => ref.invalidate(standingOrdersProvider),
        data: (list) {
          if (list.isEmpty) return _NoAccount(text: l.ordersEmpty);
          return RefreshIndicator(
            onRefresh: () => ref.refresh(standingOrdersProvider.future),
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 96),
                children: [
                  SolidCard(
                    padding: const EdgeInsets.all(8),
                    child: Column(
                      children: [
                        for (final o in list)
                          BotTile(
                            key: Key('order-${o.id}'),
                            icon: Icons.autorenew,
                            title: o.payeeName,
                            subtitle:
                                '${formatMoney(o.amount, o.currency)} · '
                                '${orderSchedule(context, monthly: o.monthly, day: o.day)}'
                                '${o.status.live ? '\n${l.orderNext}: ${_orderDate(context, o.nextRun)}' : ''}',
                            trailing: _orderPill(l, o.status),
                            onTap: () => context.push('/standing-orders/${o.id}'),
                          ),
                      ],
                    ),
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

class NewStandingOrderScreen extends ConsumerStatefulWidget {
  const NewStandingOrderScreen({super.key});

  @override
  ConsumerState<NewStandingOrderScreen> createState() => _NewStandingOrderScreenState();
}

class _NewStandingOrderScreenState extends ConsumerState<NewStandingOrderScreen> {
  final _form = GlobalKey<FormState>();
  final _number = TextEditingController();
  final _amount = TextEditingController();
  final _note = TextEditingController();
  final _attempt = _Attempt();

  OrderKind _kind = OrderKind.transfer;
  String? _institution;
  String? _biller;

  /// Who the network says is paid, and the number as it wrote it.
  ({String name, String number})? _payee;
  String? _fromId;
  bool _monthly = true;
  late int _day;
  late DateTime _start;
  DateTime? _end;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;

  @override
  void initState() {
    super.initState();
    final now = DateTime.now();
    _start = DateTime(now.year, now.month, now.day);
    _day = now.day > 28 ? 1 : now.day;
  }

  @override
  void dispose() {
    _number.dispose();
    _amount.dispose();
    _note.dispose();
    super.dispose();
  }

  void _changed([String? field]) => setState(() {
    _attempt.reset();
    _error = null;
    if (field != null) _fieldErrors = {..._fieldErrors}..remove(field);
  });

  void _payeeChanged() => setState(() {
    _payee = null;
    _attempt.reset();
    _error = null;
    _fieldErrors = {};
  });

  bool get _isWallet =>
      (ref.read(institutionsProvider).value ?? const <Institution>[])
          .where((i) => i.code == _institution)
          .firstOrNull
          ?.isWallet ??
      false;

  /// What the customer typed, as the API takes it.
  String get _typed {
    final digits = _number.text.replaceAll(RegExp(r'\D'), '');
    if (_kind == OrderKind.tips && _isWallet) {
      return '+255${digits.startsWith('0') ? digits.substring(1) : digits}';
    }
    return _kind == OrderKind.biller ? _number.text.trim() : digits;
  }

  /// The field an error about the payee points at.
  String get _numberField => switch (_kind) {
    OrderKind.transfer => 'to_account_number',
    OrderKind.tips => 'account',
    OrderKind.biller => 'reference',
  };

  Future<void> _lookup() async {
    final l = context.l10n;
    if (_kind == OrderKind.tips && _institution == null) {
      setState(() => _fieldErrors = {'institution': l.issueInstitution});
      return;
    }
    if (_kind == OrderKind.biller && _biller == null) {
      setState(() => _fieldErrors = {'biller': l.issueRequired});
      return;
    }
    if (_number.text.trim().isEmpty) {
      setState(() => _fieldErrors = {_numberField: l.issueRequired});
      _form.currentState!.validate();
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    final api = ref.read(apiProvider);
    try {
      final ({String name, String number}) who = switch (_kind) {
        OrderKind.transfer => await api.lookup(_typed).then((r) => (name: r.name, number: r.accountNumber)),
        OrderKind.tips => await api.lookupTips(_institution!, _typed).then((p) => (name: p.name, number: p.account)),
        OrderKind.biller => await api.lookupBiller(_biller!, _typed).then((p) => (name: p.name, number: p.reference)),
      };
      if (mounted) setState(() => _payee = who);
    } on ApiException catch (e) {
      if (!mounted) return;
      // The lookups name the field number or account; the order, its own.
      final s = _split(l, e, {'number', 'account', 'reference', 'to_account_number', 'institution'});
      setState(() {
        _fieldErrors = {
          for (final MapEntry(:key, :value) in s.fields.entries) (key == 'institution' ? key : _numberField): value,
        };
        _error = s.other;
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pickDate({required bool end}) async {
    final today = DateTime.now();
    final first = end ? _start : DateTime(today.year, today.month, today.day);
    final picked = await showDatePicker(
      context: context,
      initialDate: end ? (_end ?? _start.add(const Duration(days: 365))) : _start,
      firstDate: first,
      lastDate: first.add(const Duration(days: 365 * 5)),
    );
    if (picked == null || !mounted) return;
    setState(() {
      if (end) {
        _end = picked;
      } else {
        _start = picked;
        if (_end != null && _end!.isBefore(picked)) _end = null;
      }
      _attempt.reset();
      _fieldErrors = {..._fieldErrors}
        ..remove('start_date')
        ..remove('end_date');
    });
  }

  Future<void> _save(Account from) async {
    final l = context.l10n;
    if (_busy) return;
    if (_payee == null) {
      setState(() => _error = l.orderPayeeFirst);
      return;
    }
    if (!_form.currentState!.validate()) return;
    final amount = parseMoney(_amount.text, from.currency)!;
    final payee = _payee!;
    final schedule = orderSchedule(
      context,
      monthly: _monthly,
      day: _day,
      from: firstRun(monthly: _monthly, day: _day, start: _start),
      until: _end,
    );
    final fee = switch (_kind) {
      OrderKind.transfer => transferFee(from, own: false),
      OrderKind.tips => tipsFee(from),
      OrderKind.biller => billFee(from),
    };
    final order = NewStandingOrder(
      fromAccountId: from.id,
      kind: _kind,
      toAccountNumber: _kind == OrderKind.transfer ? payee.number : null,
      institution: _kind == OrderKind.tips ? _institution : null,
      account: _kind == OrderKind.tips ? payee.number : null,
      biller: _kind == OrderKind.biller ? _biller : null,
      reference: _kind == OrderKind.biller ? payee.number : null,
      amount: amount,
      note: _note.text.trim(),
      monthly: _monthly,
      day: _day,
      startDate: _start,
      endDate: _end,
    );
    setState(() => _error = null);
    try {
      final o = await _pay<StandingOrder>(
        context,
        _attempt,
        title: l.orderSetUp,
        amount: amount,
        currency: from.currency,
        rows: [
          (l.payeeLabel, payee.name),
          (_numberLabel(context), payee.number),
          (l.orderSchedule, schedule),
          (l.fromAccount, '${from.product.name} · ${from.accountNumber}'),
          if (fee != null) (l.fee, formatMoney(fee, from.currency)),
        ],
        note: l.orderEachFee,
        confirmLabel: l.orderSetUp,
        send: (key, token) {
          setState(() => _busy = true);
          return ref.read(apiProvider).createStandingOrder(order, idempotencyKey: key, confirmToken: token);
        },
      );
      if (o == null || !mounted) return;
      ref.invalidate(standingOrdersProvider);
      context.pushReplacement('/standing-orders/${o.id}');
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'amount', 'start_date', 'end_date', 'day', 'note'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other ?? s.fields['start_date'] ?? s.fields['end_date'] ?? s.fields['day'];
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
    final accounts = ref.watch(accountsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.ordersNew)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (all) {
          final usable = switch (_kind) {
            OrderKind.transfer => [
              for (final a in all)
                if (a.status == 'active') a,
            ],
            OrderKind.tips => payableAccounts(all, tips: true),
            OrderKind.biller => payableAccounts(all, tips: false),
          };
          if (usable.isEmpty) return _NoAccount(text: l.noPayAccount);
          if (_fromId == null || !usable.any((a) => a.id == _fromId)) _fromId = usable.first.id;
          final from = usable.firstWhere((a) => a.id == _fromId);
          return Form(
            key: _form,
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                children: [
                  SectionTitle(l.orderWho),
                  const SizedBox(height: 10),
                  SegmentedButton<OrderKind>(
                    segments: [
                      ButtonSegment(
                        value: OrderKind.transfer,
                        label: Text(l.orderKindTransfer, key: const Key('order-kind-transfer')),
                      ),
                      ButtonSegment(
                        value: OrderKind.tips,
                        label: Text(l.orderKindTips, key: const Key('order-kind-tips')),
                      ),
                      ButtonSegment(
                        value: OrderKind.biller,
                        label: Text(l.orderKindBill, key: const Key('order-kind-biller')),
                      ),
                    ],
                    selected: {_kind},
                    showSelectedIcon: false,
                    onSelectionChanged: _busy
                        ? null
                        : (s) {
                            _kind = s.single;
                            _institution = null;
                            _biller = null;
                            _number.clear();
                            _payeeChanged();
                          },
                  ),
                  const SizedBox(height: 14),
                  ..._payeeFields(context),
                  const SizedBox(height: 22),
                  _AmountField(controller: _amount, error: _fieldErrors['amount'], onChanged: () => _changed('amount')),
                  const SizedBox(height: 22),
                  SectionTitle(l.orderHowOften),
                  const SizedBox(height: 10),
                  SegmentedButton<bool>(
                    segments: [
                      ButtonSegment(value: true, label: Text(l.orderMonthly, key: const Key('order-monthly'))),
                      ButtonSegment(value: false, label: Text(l.orderWeekly, key: const Key('order-weekly'))),
                    ],
                    selected: {_monthly},
                    showSelectedIcon: false,
                    onSelectionChanged: _busy
                        ? null
                        : (s) {
                            _monthly = s.single;
                            _day = _monthly ? (_start.day > 28 ? 1 : _start.day) : _start.weekday;
                            _changed('day');
                          },
                  ),
                  const SizedBox(height: 14),
                  if (_monthly)
                    DropdownButtonFormField<int>(
                      key: const Key('order-day'),
                      initialValue: _day,
                      decoration: InputDecoration(labelText: l.orderDayOfMonth),
                      items: [
                        for (var d = 1; d <= 28; d++) DropdownMenuItem(value: d, child: Text(_dayOfMonth(context, d))),
                      ],
                      onChanged: _busy
                          ? null
                          : (d) {
                              if (d == null) return;
                              _day = d;
                              _changed('day');
                            },
                    )
                  else
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      children: [
                        for (var d = 1; d <= 7; d++)
                          ChoiceChip(
                            key: Key('order-weekday-$d'),
                            label: Text(_weekday(context, d, short: true)),
                            showCheckmark: false,
                            selected: _day == d,
                            onSelected: _busy
                                ? null
                                : (_) {
                                    _day = d;
                                    _changed('day');
                                  },
                          ),
                      ],
                    ),
                  const SizedBox(height: 8),
                  BotTile(
                    key: const Key('order-start'),
                    icon: Icons.event,
                    title: l.orderStarts,
                    subtitle: _orderDate(context, _start),
                    trailing: const Icon(Icons.chevron_right),
                    onTap: _busy ? null : () => _pickDate(end: false),
                  ),
                  SwitchListTile(
                    key: const Key('order-until'),
                    contentPadding: const EdgeInsets.symmetric(horizontal: 4),
                    title: Text(l.orderUntil),
                    value: _end != null,
                    onChanged: _busy
                        ? null
                        : (on) {
                            if (on) {
                              _pickDate(end: true);
                            } else {
                              setState(() => _end = null);
                            }
                          },
                  ),
                  if (_end != null)
                    BotTile(
                      key: const Key('order-end'),
                      icon: Icons.event_busy,
                      title: l.orderEnds,
                      subtitle: _orderDate(context, _end!),
                      trailing: const Icon(Icons.chevron_right),
                      onTap: _busy ? null : () => _pickDate(end: true),
                    ),
                  const SizedBox(height: 6),
                  Text(
                    orderSchedule(
                      context,
                      monthly: _monthly,
                      day: _day,
                      from: firstRun(monthly: _monthly, day: _day, start: _start),
                      until: _end,
                    ),
                    key: const Key('order-schedule'),
                    style: theme.textTheme.bodySmall,
                  ),
                  const SizedBox(height: 18),
                  _PayFrom(
                    accounts: usable,
                    value: from.id,
                    onChanged: _busy
                        ? null
                        : (id) {
                            _fromId = id;
                            _changed();
                          },
                  ),
                  const SizedBox(height: 14),
                  TextFormField(
                    key: const Key('order-note'),
                    controller: _note,
                    maxLength: 140,
                    decoration: InputDecoration(labelText: l.orderNoteLabel),
                    onChanged: (_) => _changed('note'),
                    validator: (_) => _fieldErrors['note'],
                  ),
                  if (_error != null) ...[
                    const SizedBox(height: 12),
                    NoticeCard(
                      key: const Key('pay-error'),
                      text: _error is String ? _error as String : errorText(l, _error!),
                    ),
                  ],
                  const SizedBox(height: 18),
                  BusyButton(
                    key: const Key('order-save'),
                    label: _payee == null ? l.checkName : l.orderSetUp,
                    busy: _busy,
                    onPressed: () => _payee == null ? _lookup() : _save(from),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }

  /// What the payee's number is called: an account, a phone, a meter.
  String _numberLabel(BuildContext context) {
    final l = context.l10n;
    return switch (_kind) {
      OrderKind.transfer => l.accountNumberLabel,
      OrderKind.tips => _isWallet ? l.phoneNumber : l.accountNumberLabel,
      OrderKind.biller =>
        (ref.read(billersProvider).value ?? const <Biller>[])
                .where((b) => b.code == _biller)
                .firstOrNull
                ?.refLabelIn(Localizations.localeOf(context).languageCode) ??
            l.accountNumberLabel,
    };
  }

  List<Widget> _payeeFields(BuildContext context) {
    final l = context.l10n;
    final language = Localizations.localeOf(context).languageCode;
    final checkButton = _payee == null
        ? TextButton(key: const Key('check-name'), onPressed: _busy ? null : _lookup, child: Text(l.checkName))
        : null;
    switch (_kind) {
      case OrderKind.transfer:
        return [
          TextFormField(
            key: const Key('order-number'),
            controller: _number,
            decoration: InputDecoration(labelText: l.accountNumberLabel, suffixIcon: checkButton),
            keyboardType: TextInputType.number,
            inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d ]'))],
            onChanged: (_) => _payeeChanged(),
            validator: (_) => _fieldErrors[_numberField],
          ),
          if (_payee != null) ...[const SizedBox(height: 10), _Confirmed(l.botNameConfirmed(_payee!.name))],
        ];
      case OrderKind.tips:
        final institutions = ref.watch(institutionsProvider);
        return [
          if (institutions.hasError)
            ErrorPanel(error: institutions.error!, onRetry: () => ref.invalidate(institutionsProvider))
          else
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final i in institutions.value ?? const <Institution>[])
                  ChoiceChip(
                    key: Key('inst-${i.code}'),
                    label: Text(i.name),
                    selected: _institution == i.code,
                    onSelected: _busy
                        ? null
                        : (_) {
                            _institution = i.code;
                            _payeeChanged();
                          },
                  ),
              ],
            ),
          if (_fieldErrors['institution'] != null)
            Padding(
              padding: const EdgeInsets.only(top: 6, left: 4),
              child: Text(_fieldErrors['institution']!, style: TextStyle(color: Theme.of(context).colorScheme.error)),
            ),
          const SizedBox(height: 12),
          TextFormField(
            key: const Key('order-number'),
            controller: _number,
            decoration: InputDecoration(
              labelText: _isWallet ? l.phoneNumber : l.accountNumberLabel,
              prefixText: _isWallet ? '+255 ' : null,
              suffixIcon: checkButton,
            ),
            keyboardType: TextInputType.phone,
            inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d ]'))],
            onChanged: (_) => _payeeChanged(),
            validator: (_) => _fieldErrors[_numberField],
          ),
          if (_payee != null) ...[const SizedBox(height: 10), _Confirmed(l.nameConfirmed(_payee!.name))],
        ];
      case OrderKind.biller:
        final billers = ref.watch(billersProvider).value ?? const <Biller>[];
        final biller = billers.where((b) => b.code == _biller).firstOrNull;
        return [
          DropdownButtonFormField<String>(
            key: const Key('order-biller'),
            initialValue: _biller,
            isExpanded: true,
            decoration: InputDecoration(labelText: l.orderBiller, errorText: _fieldErrors['biller']),
            items: [
              for (final b in billers)
                if (b.code != 'MERCHANT') DropdownMenuItem(value: b.code, child: Text(b.name)),
            ],
            onChanged: _busy
                ? null
                : (code) {
                    _biller = code;
                    _number.clear();
                    _payeeChanged();
                  },
          ),
          const SizedBox(height: 12),
          TextFormField(
            key: const Key('order-number'),
            controller: _number,
            decoration: InputDecoration(
              labelText: biller?.refLabelIn(language) ?? l.payeeLabel,
              suffixIcon: checkButton,
            ),
            onChanged: (_) => _payeeChanged(),
            validator: (_) => _fieldErrors[_numberField],
          ),
          if (_payee != null) ...[
            const SizedBox(height: 10),
            _Confirmed(l.payeeConfirmed(_payee!.name, biller?.name ?? '')),
          ],
        ];
    }
  }
}

class StandingOrderScreen extends ConsumerStatefulWidget {
  const StandingOrderScreen({super.key, required this.id});

  final String id;

  @override
  ConsumerState<StandingOrderScreen> createState() => _StandingOrderScreenState();
}

class _StandingOrderScreenState extends ConsumerState<StandingOrderScreen> {
  bool _busy = false;

  Future<void> _change(Future<StandingOrder> Function() act) async {
    setState(() => _busy = true);
    try {
      await act();
      ref.invalidate(standingOrderProvider(widget.id));
      ref.invalidate(standingOrdersProvider);
    } on ApiException catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(content: Text(errorText(context.l10n, e))));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _cancel() async {
    final l = context.l10n;
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l.orderCancelAsk),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.orderKeep)),
          FilledButton(
            key: const Key('order-cancel-yes'),
            onPressed: () => Navigator.pop(context, true),
            child: Text(l.orderCancel),
          ),
        ],
      ),
    );
    if (ok == true && mounted) await _change(() => ref.read(apiProvider).cancelStandingOrder(widget.id));
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final order = ref.watch(standingOrderProvider(widget.id));
    return Scaffold(
      appBar: AppBar(title: Text(l.ordersTitle)),
      body: AsyncView(
        value: order,
        onRetry: () => ref.invalidate(standingOrderProvider(widget.id)),
        data: (o) => RefreshIndicator(
          onRefresh: () => ref.refresh(standingOrderProvider(widget.id).future),
          child: FormWidth(
            child: ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
              children: [
                FrostedCard(
                  padding: const EdgeInsets.all(22),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(child: Text(o.payeeName, style: theme.textTheme.titleMedium)),
                          _orderPill(l, o.status),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Text(
                        formatMoney(o.amount, o.currency),
                        key: const Key('order-amount'),
                        style: theme.textTheme.headlineMedium?.copyWith(fontWeight: FontWeight.w300),
                      ),
                      const SizedBox(height: 4),
                      Text(orderSchedule(context, monthly: o.monthly, day: o.day, until: o.endDate)),
                    ],
                  ),
                ),
                if (o.status == OrderStatus.paused && o.failures >= 3) ...[
                  const SizedBox(height: 12),
                  NoticeCard(key: const Key('order-paused-note'), text: l.orderPausedNote),
                ],
                const SizedBox(height: 14),
                SolidCard(
                  padding: const EdgeInsets.all(8),
                  child: Column(
                    children: [
                      if (o.status.live)
                        BotTile(icon: Icons.event, title: l.orderNext, subtitle: _orderDate(context, o.nextRun)),
                      BotTile(
                        icon: Icons.north_east,
                        title: l.orderTo,
                        subtitle: [
                          if (o.targetName.isNotEmpty) o.targetName,
                          o.reference.isNotEmpty ? o.reference : o.target,
                        ].join(' · '),
                      ),
                      BotTile(
                        icon: Icons.account_balance_wallet_outlined,
                        title: l.fromAccount,
                        subtitle: o.fromAccountNumber,
                      ),
                      if (o.note.isNotEmpty) BotTile(icon: Icons.notes, title: o.note),
                    ],
                  ),
                ),
                if (o.runs.isNotEmpty) ...[
                  const SizedBox(height: 18),
                  SectionTitle(l.orderRuns),
                  const SizedBox(height: 8),
                  SolidCard(
                    padding: const EdgeInsets.all(8),
                    child: Column(
                      children: [
                        for (final r in o.runs)
                          BotTile(
                            icon: switch (r.result) {
                              'paid' => Icons.check,
                              'held' => Icons.hourglass_top,
                              _ => Icons.close,
                            },
                            title: switch (r.result) {
                              'paid' => l.orderRunPaid,
                              'held' => l.orderRunHeld,
                              _ => l.orderRunFailed,
                            },
                            subtitle: [
                              _orderDate(context, r.date),
                              if (r.reason.isNotEmpty)
                                errorText(l, ApiException(code: r.reason, message: r.reason, status: 422)),
                            ].join(' · '),
                            onTap: r.paymentId != null ? () => context.push('/payments/${r.paymentId}') : null,
                          ),
                      ],
                    ),
                  ),
                ],
                if (o.status.live) ...[
                  const SizedBox(height: 22),
                  Row(
                    children: [
                      Expanded(
                        child: OutlinedButton(
                          key: const Key('order-cancel'),
                          onPressed: _busy ? null : _cancel,
                          child: FittedBox(fit: BoxFit.scaleDown, child: Text(l.orderCancel)),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: FilledButton(
                          key: const Key('order-toggle'),
                          onPressed: _busy
                              ? null
                              : () => _change(
                                  () => ref
                                      .read(apiProvider)
                                      .setStandingOrderStatus(
                                        widget.id,
                                        o.status == OrderStatus.paused ? OrderStatus.active : OrderStatus.paused,
                                      ),
                                ),
                          child: FittedBox(
                            fit: BoxFit.scaleDown,
                            child: Text(o.status == OrderStatus.paused ? l.orderResume : l.orderPause),
                          ),
                        ),
                      ),
                    ],
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
