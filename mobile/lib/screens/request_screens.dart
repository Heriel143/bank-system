part of 'pay_screens.dart';

// Requests: asking another BOT customer for money, and paying or declining
// what was asked of you. Asking takes no PIN; paying is a transfer, which
// does.

StatusPill _requestPill(AppLocalizations l, RequestStatus s) => switch (s) {
  RequestStatus.pending => StatusPill(l.requestStatusPending, tone: PillTone.peach),
  RequestStatus.paying => StatusPill(l.requestStatusPaying, tone: PillTone.peach),
  RequestStatus.paid => StatusPill(l.requestStatusPaid),
  RequestStatus.declined => StatusPill(l.requestStatusDeclined, tone: PillTone.lilac),
  RequestStatus.cancelled => StatusPill(l.requestStatusCancelled, tone: PillTone.lilac),
  RequestStatus.expired => StatusPill(l.requestStatusExpired, tone: PillTone.lilac),
};

class RequestsScreen extends ConsumerWidget {
  const RequestsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final requests = ref.watch(moneyRequestsProvider);
    Widget section(String title, List<MoneyRequest> list) => Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SizedBox(height: 14),
        SectionTitle(title),
        const SizedBox(height: 8),
        SolidCard(
          padding: const EdgeInsets.all(8),
          child: Column(
            children: [
              for (final m in list)
                BotTile(
                  key: Key('request-${m.id}'),
                  icon: m.incoming ? Icons.south_west : Icons.north_east,
                  title: m.name,
                  subtitle: [formatMoney(m.amount, m.currency), if (m.note.isNotEmpty) m.note].join(' · '),
                  trailing: _requestPill(l, m.status),
                  onTap: () => context.push('/requests/${m.id}'),
                ),
            ],
          ),
        ),
      ],
    );
    return Scaffold(
      appBar: AppBar(title: Text(l.requestsTitle)),
      floatingActionButton: FloatingActionButton.extended(
        key: const Key('request-new'),
        onPressed: () => context.push('/requests/new'),
        icon: const Icon(Icons.add),
        label: Text(l.requestsAsk),
      ),
      body: AsyncView(
        value: requests,
        onRetry: () => ref.invalidate(moneyRequestsProvider),
        data: (list) {
          if (list.isEmpty) return _NoAccount(text: l.requestsEmpty);
          final incoming = [
            for (final m in list)
              if (m.incoming) m,
          ];
          final outgoing = [
            for (final m in list)
              if (!m.incoming) m,
          ];
          return RefreshIndicator(
            onRefresh: () => ref.refresh(moneyRequestsProvider.future),
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 0, 20, 96),
                children: [
                  if (incoming.isNotEmpty) section(l.requestsIncoming, incoming),
                  if (outgoing.isNotEmpty) section(l.requestsOutgoing, outgoing),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}

class NewRequestScreen extends ConsumerStatefulWidget {
  const NewRequestScreen({super.key});

  @override
  ConsumerState<NewRequestScreen> createState() => _NewRequestScreenState();
}

class _NewRequestScreenState extends ConsumerState<NewRequestScreen> {
  final _form = GlobalKey<FormState>();
  final _number = TextEditingController();
  final _amount = TextEditingController();
  final _note = TextEditingController();

  Recipient? _payer;
  String? _intoId;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;

  @override
  void dispose() {
    _number.dispose();
    _amount.dispose();
    _note.dispose();
    super.dispose();
  }

  String get _digits => _number.text.replaceAll(RegExp(r'\D'), '');

  Future<void> _lookup() async {
    final l = context.l10n;
    if (_digits.isEmpty) {
      setState(() => _fieldErrors = {'payer_account_number': l.issueRequired});
      _form.currentState!.validate();
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final r = await ref.read(apiProvider).lookup(_digits);
      if (!mounted) return;
      setState(() {
        if (r.own) {
          _fieldErrors = {'payer_account_number': l.issueAskYourself};
        } else {
          _payer = r;
        }
      });
      _form.currentState!.validate();
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'number', 'to_account_number'});
      setState(() {
        _fieldErrors = {if (s.fields.isNotEmpty) 'payer_account_number': s.fields.values.first};
        _error = s.other;
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _send(Account into) async {
    if (_busy) return;
    if (_payer == null) return _lookup();
    if (!_form.currentState!.validate()) return;
    final l = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final m = await ref
          .read(apiProvider)
          .requestMoney(
            accountId: into.id,
            payerAccountNumber: _payer!.accountNumber,
            amount: parseMoney(_amount.text, into.currency)!,
            note: _note.text.trim(),
          );
      if (!mounted) return;
      ref.invalidate(moneyRequestsProvider);
      context.pushReplacement('/requests/${m.id}');
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'amount', 'note', 'payer_account_number'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other;
        if (s.fields.containsKey('payer_account_number')) _payer = null;
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final accounts = ref.watch(accountsProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.requestsAsk)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (all) {
          final usable = [
            for (final a in all)
              if (a.status == 'active' || a.status == 'dormant') a,
          ];
          if (usable.isEmpty) return _NoAccount(text: l.noPayAccount);
          if (_intoId == null || !usable.any((a) => a.id == _intoId)) _intoId = usable.first.id;
          final into = usable.firstWhere((a) => a.id == _intoId);
          return Form(
            key: _form,
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                children: [
                  SectionTitle(l.requestWho),
                  const SizedBox(height: 10),
                  TextFormField(
                    key: const Key('request-number'),
                    controller: _number,
                    decoration: InputDecoration(
                      labelText: l.accountNumberLabel,
                      suffixIcon: _payer == null
                          ? TextButton(
                              key: const Key('check-name'),
                              onPressed: _busy ? null : _lookup,
                              child: Text(l.checkName),
                            )
                          : null,
                    ),
                    keyboardType: TextInputType.number,
                    inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d ]'))],
                    onChanged: (_) => setState(() {
                      _payer = null;
                      _error = null;
                      _fieldErrors = {..._fieldErrors}..remove('payer_account_number');
                    }),
                    onFieldSubmitted: (_) => _lookup(),
                    validator: (_) => _fieldErrors['payer_account_number'],
                  ),
                  if (_payer != null) ...[const SizedBox(height: 10), _Confirmed(l.botNameConfirmed(_payer!.name))],
                  const SizedBox(height: 22),
                  _AmountField(
                    controller: _amount,
                    error: _fieldErrors['amount'],
                    onChanged: () => setState(() => _fieldErrors = {..._fieldErrors}..remove('amount')),
                  ),
                  const SizedBox(height: 18),
                  DropdownButtonFormField<String>(
                    key: const Key('request-into'),
                    initialValue: into.id,
                    isExpanded: true,
                    decoration: InputDecoration(labelText: l.requestInto),
                    items: [
                      for (final a in usable)
                        DropdownMenuItem(
                          value: a.id,
                          child: Text('${a.product.name} · ${a.accountNumber}', overflow: TextOverflow.ellipsis),
                        ),
                    ],
                    onChanged: _busy ? null : (id) => setState(() => _intoId = id),
                  ),
                  const SizedBox(height: 14),
                  TextFormField(
                    key: const Key('request-note'),
                    controller: _note,
                    maxLength: 140,
                    decoration: InputDecoration(labelText: l.requestNoteLabel),
                    onChanged: (_) => _fieldErrors.containsKey('note')
                        ? setState(() => _fieldErrors = {..._fieldErrors}..remove('note'))
                        : null,
                    validator: (_) => _fieldErrors['note'],
                  ),
                  Text(l.requestFreeNote, style: Theme.of(context).textTheme.bodySmall),
                  if (_error != null) ...[
                    const SizedBox(height: 12),
                    NoticeCard(key: const Key('pay-error'), text: errorText(l, _error!)),
                  ],
                  const SizedBox(height: 18),
                  BusyButton(
                    key: const Key('request-send'),
                    label: _payer == null ? l.checkName : l.requestSend,
                    busy: _busy,
                    onPressed: () => _send(into),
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

class RequestScreen extends ConsumerStatefulWidget {
  const RequestScreen({super.key, required this.id});

  final String id;

  @override
  ConsumerState<RequestScreen> createState() => _RequestScreenState();
}

class _RequestScreenState extends ConsumerState<RequestScreen> {
  final _attempt = _Attempt();
  String? _fromId;
  bool _busy = false;
  Object? _error;

  void _refreshAll() {
    ref.invalidate(moneyRequestProvider(widget.id));
    ref.invalidate(moneyRequestsProvider);
  }

  Future<void> _answer(Future<MoneyRequest> Function() act) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await act();
      _refreshAll();
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<bool> _ask(String text, String yes, Key yesKey) async {
    final l = context.l10n;
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(text),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.requestKeep)),
          FilledButton(key: yesKey, onPressed: () => Navigator.pop(context, true), child: Text(yes)),
        ],
      ),
    );
    return ok == true && mounted;
  }

  Future<void> _payIt(MoneyRequest m, Account from) async {
    final l = context.l10n;
    if (_busy) return;
    final fee = transferFee(from, own: false);
    setState(() => _error = null);
    try {
      final t = await _pay<Transfer>(
        context,
        _attempt,
        title: l.requestPayTitle,
        amount: m.amount,
        currency: m.currency,
        rows: [
          (l.payeeLabel, m.name),
          (l.accountNumberLabel, m.toAccountNumber),
          if (m.note.isNotEmpty) (l.requestFor, m.note),
          (l.fromAccount, '${from.product.name} · ${from.accountNumber}'),
          if (fee != null) (l.fee, formatMoney(fee, from.currency)),
        ],
        confirmLabel: l.requestPay(formatMoney(m.amount, m.currency)),
        send: (key, token) {
          setState(() => _busy = true);
          return ref
              .read(apiProvider)
              .sendTransfer(
                from.id,
                TransferRequest(toAccountNumber: m.toAccountNumber, amount: m.amount, note: m.note, requestId: m.id),
                idempotencyKey: key,
                confirmToken: token,
              );
        },
      );
      if (t == null || !mounted) return;
      _attempt.reset();
      ref.invalidate(accountsProvider);
      ref.invalidate(accountProvider(from.id));
      ref.invalidate(recentActivityProvider);
      _refreshAll();
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final request = ref.watch(moneyRequestProvider(widget.id));
    return Scaffold(
      appBar: AppBar(title: Text(l.requestsTitle)),
      body: AsyncView(
        value: request,
        onRetry: () => ref.invalidate(moneyRequestProvider(widget.id)),
        data: (m) {
          final open = m.status == RequestStatus.pending;
          final accounts = ref.watch(accountsProvider).value ?? const <Account>[];
          final payFrom = [
            for (final a in accounts)
              if (a.status == 'active' && a.currency == m.currency) a,
          ];
          if (_fromId == null || !payFrom.any((a) => a.id == _fromId)) _fromId = payFrom.firstOrNull?.id;
          final from = payFrom.where((a) => a.id == _fromId).firstOrNull;
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
              children: [
                FrostedCard(
                  padding: const EdgeInsets.all(22),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              m.incoming ? l.requestAsksYou(m.name) : l.requestYouAsked(m.name),
                              style: theme.textTheme.titleMedium,
                            ),
                          ),
                          _requestPill(l, m.status),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Text(
                        formatMoney(m.amount, m.currency),
                        key: const Key('request-amount'),
                        style: theme.textTheme.headlineMedium?.copyWith(fontWeight: FontWeight.w300),
                      ),
                      if (m.note.isNotEmpty) ...[const SizedBox(height: 4), Text(m.note)],
                      if (open) ...[
                        const SizedBox(height: 8),
                        Text(
                          l.requestExpires(_orderDate(context, m.expiresAt.toLocal())),
                          style: theme.textTheme.bodySmall,
                        ),
                      ],
                    ],
                  ),
                ),
                const SizedBox(height: 14),
                SolidCard(
                  padding: const EdgeInsets.all(8),
                  child: BotTile(
                    icon: Icons.account_balance_outlined,
                    title: l.requestInto,
                    subtitle: m.toAccountNumber,
                  ),
                ),
                if (m.status == RequestStatus.paid && m.incoming) ...[
                  const SizedBox(height: 12),
                  _Confirmed(l.requestPaidNote(m.name), key: const Key('request-paid')),
                ],
                if (open && m.incoming && from != null) ...[
                  const SizedBox(height: 18),
                  _PayFrom(
                    accounts: payFrom,
                    value: from.id,
                    onChanged: _busy
                        ? null
                        : (id) => setState(() {
                            _fromId = id;
                            _attempt.reset();
                          }),
                  ),
                ],
                if (_error != null) ...[
                  const SizedBox(height: 12),
                  NoticeCard(key: const Key('pay-error'), text: errorText(l, _error!)),
                ],
                if (open && m.incoming) ...[
                  const SizedBox(height: 22),
                  Row(
                    children: [
                      Expanded(
                        child: OutlinedButton(
                          key: const Key('request-decline'),
                          onPressed: _busy
                              ? null
                              : () async {
                                  if (await _ask(
                                    l.requestDeclineAsk(m.name),
                                    l.requestDecline,
                                    const Key('request-decline-yes'),
                                  )) {
                                    await _answer(() => ref.read(apiProvider).declineRequest(m.id));
                                  }
                                },
                          child: FittedBox(fit: BoxFit.scaleDown, child: Text(l.requestDecline)),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: FilledButton(
                          key: const Key('request-pay'),
                          onPressed: _busy || from == null ? null : () => _payIt(m, from),
                          child: FittedBox(
                            fit: BoxFit.scaleDown,
                            child: Text(l.requestPay(formatMoney(m.amount, m.currency))),
                          ),
                        ),
                      ),
                    ],
                  ),
                ],
                if (open && !m.incoming) ...[
                  const SizedBox(height: 22),
                  OutlinedButton(
                    key: const Key('request-cancel'),
                    onPressed: _busy
                        ? null
                        : () async {
                            if (await _ask(l.requestCancel, l.requestCancel, const Key('request-cancel-yes'))) {
                              await _answer(() => ref.read(apiProvider).cancelRequest(m.id));
                            }
                          },
                    child: Text(l.requestCancel),
                  ),
                ],
              ],
            ),
          );
        },
      ),
    );
  }
}
