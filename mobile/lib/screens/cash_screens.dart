part of 'pay_screens.dart';

// Cash without a card: a one-time code for an agent or ATM, the codes
// still waiting, and where to find an agent. The amount and fee are held
// when the code is made; a code not used in 30 minutes gives them back.

/// Shilling accounts that can take cash out with a code.
List<Account> cashAccounts(List<Account> all) => [
  for (final a in all)
    if (a.status == 'active' && a.currency == 'TZS' && cashFee(a) != null) a,
];

/// TSh 1,000 at an agent; TSh 10,000 notes at an ATM. In minor units.
int _cashStep(CashPlace p) => p == CashPlace.atm ? 1000000 : 100000;

/// Minutes and seconds: 29:41.
String _mmss(Duration d) {
  final s = d.isNegative ? 0 : d.inSeconds;
  return '${s ~/ 60}:${(s % 60).toString().padLeft(2, '0')}';
}

class WithdrawScreen extends ConsumerStatefulWidget {
  const WithdrawScreen({super.key});

  @override
  ConsumerState<WithdrawScreen> createState() => _WithdrawScreenState();
}

class _WithdrawScreenState extends ConsumerState<WithdrawScreen> {
  static const _chips = [2000000, 5000000, 10000000]; // 20k, 50k, 100k

  final _form = GlobalKey<FormState>();
  final _other = TextEditingController();
  final _attempt = _Attempt();

  CashPlace _place = CashPlace.agent;
  int? _chip = 10000000; // null: Other
  String? _fromId;
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;

  /// The code just made: shown here only, once.
  Withdrawal? _code;
  Timer? _tick;
  int _ticks = 0;

  /// The code as the bank last told it: used at an agent, or given back
  /// some other way, while this screen was open.
  Withdrawal? _finished;

  @override
  void dispose() {
    _tick?.cancel();
    _other.dispose();
    super.dispose();
  }

  void _changed() => setState(() {
    _attempt.reset();
    _error = null;
    _fieldErrors = {};
  });

  int? get _amount => _chip ?? parseMoney(_other.text, 'TZS');

  String? _checkAmount(AppLocalizations l) {
    final a = _amount;
    if (a == null || a <= 0) return _other.text.trim().isEmpty ? l.issueRequired : l.issueAmount;
    if (a < 100000 || a > 100000000) return l.issueCashRange;
    if (a % _cashStep(_place) != 0) return l.issueCashStep;
    return _fieldErrors['amount'];
  }

  Future<void> _make(Account from) async {
    final l = context.l10n;
    if (_busy) return;
    if (_chip == null && !_form.currentState!.validate()) return;
    final problem = _chip == null ? null : _checkAmount(l);
    if (problem != null) {
      setState(() => _error = problem);
      return;
    }
    final amount = _amount!;
    final fee = cashFee(from) ?? 0;
    setState(() => _error = null);
    try {
      final w = await _pay<Withdrawal>(
        context,
        _attempt,
        title: l.withdrawTitle,
        amount: amount,
        currency: 'TZS',
        rows: [
          (l.withdrawTitle, _place == CashPlace.atm ? l.withdrawAtAtm : l.withdrawAtAgent),
          (l.fromAccount, '${from.product.name} · ${from.accountNumber}'),
          (l.fee, formatMoney(fee, 'TZS')),
          (l.total, formatMoney(amount + fee, 'TZS')),
        ],
        note: l.withdrawHeld,
        confirmLabel: l.withdrawGetCode(formatMoney(amount, 'TZS')),
        send: (key, token) {
          setState(() => _busy = true);
          return ref
              .read(apiProvider)
              .createWithdrawal(from.id, place: _place, amount: amount, idempotencyKey: key, confirmToken: token);
        },
      );
      if (w == null || !mounted) return;
      _refresh(ref, from.id);
      ref.invalidate(withdrawalsProvider);
      _attempt.reset();
      setState(() {
        _code = w;
        _finished = null;
      });
      _tick?.cancel();
      _ticks = 0;
      _tick = Timer.periodic(const Duration(seconds: 1), (_) {
        if (!mounted) return;
        setState(() {});
        // Every few seconds, ask whether the agent has paid it out.
        if (++_ticks % 5 == 0) _check();
      });
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'amount'});
      setState(() {
        _fieldErrors = s.fields;
        _error = s.other ?? (_chip != null ? s.fields['amount'] : null);
        if (s.fields.isNotEmpty) _attempt.reset();
      });
      _form.currentState?.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _check() async {
    final code = _code;
    if (code == null || _finished != null) return;
    try {
      final now = (await ref.read(apiProvider).withdrawals()).where((w) => w.id == code.id).firstOrNull;
      if (!mounted || now == null || now.waiting || _code?.id != code.id) return;
      _tick?.cancel();
      _refresh(ref, code.accountId);
      ref.invalidate(withdrawalsProvider);
      setState(() => _finished = now);
    } on ApiException {
      // Offline for a moment: the next tick asks again.
    }
  }

  Future<void> _cancel(Withdrawal w) async {
    final l = context.l10n;
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l.withdrawCancelAsk(formatMoney(w.amount + w.fee, w.currency))),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.withdrawKeep)),
          FilledButton(
            key: const Key('withdraw-cancel-yes'),
            onPressed: () => Navigator.pop(context, true),
            child: Text(l.withdrawCancel),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;
    setState(() => _busy = true);
    try {
      await ref.read(apiProvider).cancelWithdrawal(w.id);
      if (!mounted) return;
      _refresh(ref, w.accountId);
      ref.invalidate(withdrawalsProvider);
      if (_code?.id == w.id) {
        _tick?.cancel();
        setState(() => _code = null);
      }
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(content: Text(l.withdrawCancelled)));
    } on ApiException catch (e) {
      if (!mounted) return;
      ref.invalidate(withdrawalsProvider);
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(content: Text(errorText(l, e))));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return Scaffold(
      appBar: AppBar(title: Text(l.withdrawTitle)),
      body: GlowBackground(
        child: _code != null
            ? _CodeView(
                code: _code!,
                finished: _finished,
                busy: _busy,
                onCancel: () => _cancel(_code!),
                onAnother: () {
                  _tick?.cancel();
                  ref.invalidate(withdrawalsProvider);
                  setState(() {
                    _code = null;
                    _finished = null;
                  });
                },
              )
            : _formView(context),
      ),
    );
  }

  Widget _formView(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final accounts = ref.watch(accountsProvider);
    return AsyncView(
      value: accounts,
      onRetry: () => ref.invalidate(accountsProvider),
      data: (all) {
        final usable = cashAccounts(all);
        if (usable.isEmpty) return _NoAccount(text: l.noCashAccount);
        if (_fromId == null || !usable.any((a) => a.id == _fromId)) _fromId = usable.first.id;
        final from = usable.firstWhere((a) => a.id == _fromId);
        final fee = cashFee(from) ?? 0;
        final amount = _amount ?? 0;
        final waiting = ref.watch(withdrawalsProvider).value?.where((w) => w.waiting).toList() ?? const [];
        return Form(
          key: _form,
          child: FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
              children: [
                SegmentedButton<CashPlace>(
                  segments: [
                    ButtonSegment(
                      value: CashPlace.agent,
                      label: Text(l.withdrawAtAgent, key: const Key('withdraw-agent')),
                    ),
                    ButtonSegment(
                      value: CashPlace.atm,
                      label: Text(l.withdrawAtAtm, key: const Key('withdraw-atm')),
                    ),
                  ],
                  selected: {_place},
                  showSelectedIcon: false,
                  onSelectionChanged: _busy
                      ? null
                      : (s) {
                          _place = s.single;
                          _changed();
                        },
                ),
                const SizedBox(height: 18),
                Row(
                  children: [
                    for (final (i, c) in [..._chips, null].indexed) ...[
                      if (i > 0) const SizedBox(width: 8),
                      Expanded(
                        child: ChoiceChip(
                          key: Key('withdraw-chip-${c ?? 'other'}'),
                          label: SizedBox(
                            width: double.infinity,
                            child: Text(c == null ? l.withdrawOther : '${c ~/ 100000}k', textAlign: TextAlign.center),
                          ),
                          showCheckmark: false,
                          selected: _chip == c,
                          onSelected: _busy
                              ? null
                              : (_) {
                                  _chip = c;
                                  _changed();
                                },
                        ),
                      ),
                    ],
                  ],
                ),
                if (_chip == null) ...[
                  const SizedBox(height: 16),
                  _AmountField(
                    controller: _other,
                    error: _checkAmount(l),
                    helper: l.withdrawAmountHint,
                    quick: const [1000000, 3000000, 20000000, 50000000],
                    onChanged: _changed,
                  ),
                ],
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
                const SizedBox(height: 10),
                Text(
                  l.charge(formatMoney(fee, 'TZS')),
                  key: const Key('withdraw-fee'),
                  style: theme.textTheme.bodySmall,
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
                  key: const Key('withdraw-get'),
                  label: l.withdrawGetCode(formatMoney(amount, 'TZS')),
                  busy: _busy,
                  onPressed: () => _make(from),
                ),
                const SizedBox(height: 10),
                OutlinedButton.icon(
                  key: const Key('withdraw-agents'),
                  onPressed: () => context.push('/agents'),
                  icon: const Icon(Icons.place_outlined, size: 18),
                  label: Text(l.withdrawFindAgent),
                ),
                if (waiting.isNotEmpty) ...[
                  const SizedBox(height: 24),
                  SectionTitle(l.withdrawWaiting),
                  const SizedBox(height: 6),
                  Text(l.withdrawWaitingNote, style: theme.textTheme.bodySmall),
                  const SizedBox(height: 10),
                  SolidCard(
                    padding: const EdgeInsets.all(8),
                    child: Column(
                      children: [
                        for (final w in waiting)
                          BotTile(
                            key: Key('waiting-${w.id}'),
                            icon: w.place == CashPlace.atm ? Icons.atm : Icons.storefront_outlined,
                            title: formatMoney(w.amount, w.currency),
                            subtitle: l.withdrawMinutesLeft(
                              '${w.expiresAt.difference(DateTime.now()).inMinutes.clamp(0, 30)}',
                            ),
                            trailing: TextButton(
                              key: Key('cancel-${w.id}'),
                              onPressed: _busy ? null : () => _cancel(w),
                              child: Text(l.withdrawCancel),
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
      },
    );
  }
}

/// The code card, as the design draws it: six digits, the time left, the
/// steps, and Cancel and Find an agent.
class _CodeView extends StatelessWidget {
  const _CodeView({
    required this.code,
    this.finished,
    required this.busy,
    required this.onCancel,
    required this.onAnother,
  });

  final Withdrawal code;
  final Withdrawal? finished;
  final bool busy;
  final VoidCallback onCancel;
  final VoidCallback onAnother;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final left = code.expiresAt.difference(DateTime.now());
    final total = code.expiresAt.difference(code.createdAt).inSeconds.clamp(1, 1 << 30);
    final expired = left.inSeconds <= 0;
    final atm = code.place == CashPlace.atm;
    final done = finished;
    if (done != null) {
      final used = done.status == WithdrawalStatus.used;
      return SafeArea(
        child: FormWidth(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
            children: [
              FrostedCard(
                key: const Key('withdraw-finished'),
                padding: const EdgeInsets.fromLTRB(22, 28, 22, 28),
                child: Column(
                  children: [
                    Icon(used ? Icons.check_circle_outline : Icons.undo, size: 44),
                    const SizedBox(height: 12),
                    Text(
                      used ? l.withdrawPaidOut(formatMoney(done.amount, done.currency)) : l.withdrawCancelled,
                      textAlign: TextAlign.center,
                      style: used ? theme.textTheme.titleLarge : theme.textTheme.bodyLarge,
                    ),
                    if (used && done.usedBy.isNotEmpty) ...[
                      const SizedBox(height: 8),
                      Text(l.withdrawPaidAt(done.usedBy), textAlign: TextAlign.center),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 18),
              FilledButton(key: const Key('withdraw-done'), onPressed: onAnother, child: Text(l.withdrawDone)),
            ],
          ),
        ),
      );
    }
    final steps = [
      atm ? l.withdrawStepAtm : l.withdrawStepAgent,
      atm ? l.withdrawStepEnter : l.withdrawStepGive,
      l.withdrawStepCount,
    ];
    return SafeArea(
      child: FormWidth(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
          children: [
            FrostedCard(
              padding: const EdgeInsets.fromLTRB(22, 24, 22, 24),
              child: Column(
                children: [
                  Text(
                    l.withdrawCodeFor(formatMoney(code.amount, code.currency)),
                    textAlign: TextAlign.center,
                    style: theme.textTheme.bodySmall,
                  ),
                  const SizedBox(height: 16),
                  if (expired)
                    Text(l.withdrawExpired, key: const Key('withdraw-expired'), textAlign: TextAlign.center)
                  else ...[
                    Semantics(
                      label: code.code.split('').join(' '),
                      excludeSemantics: true,
                      child: Row(
                        key: const Key('withdraw-code'),
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          for (final (i, d) in code.code.split('').indexed) ...[
                            if (i > 0) const SizedBox(width: 8),
                            Flexible(
                              child: Container(
                                constraints: const BoxConstraints(maxWidth: 42),
                                height: 56,
                                alignment: Alignment.center,
                                decoration: BoxDecoration(
                                  color: theme.colorScheme.surface,
                                  borderRadius: BorderRadius.circular(12),
                                ),
                                child: Text(
                                  d,
                                  style: theme.textTheme.headlineMedium?.copyWith(fontWeight: FontWeight.w600),
                                ),
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                    const SizedBox(height: 16),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        const Icon(Icons.schedule, size: 16),
                        const SizedBox(width: 8),
                        Flexible(
                          child: Text(
                            l.withdrawValidFor(_mmss(left)),
                            key: const Key('withdraw-left'),
                            style: theme.textTheme.labelLarge,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    ClipRRect(
                      borderRadius: BorderRadius.circular(999),
                      child: LinearProgressIndicator(
                        value: left.inSeconds / total,
                        minHeight: 6,
                        color: theme.colorScheme.onSurface,
                        backgroundColor: theme.colorScheme.onSurface.withValues(alpha: 0.08),
                      ),
                    ),
                    const SizedBox(height: 12),
                    Text(l.withdrawHeld, textAlign: TextAlign.center, style: theme.textTheme.bodySmall),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 18),
            if (!expired) ...[
              for (final (i, s) in steps.indexed)
                Padding(
                  padding: const EdgeInsets.only(bottom: 10),
                  child: Row(
                    children: [
                      CircleAvatar(
                        radius: 14,
                        backgroundColor: theme.colorScheme.onSurface,
                        foregroundColor: theme.colorScheme.surface,
                        child: Text(
                          '${i + 1}',
                          style: theme.textTheme.labelSmall?.copyWith(color: theme.colorScheme.surface),
                        ),
                      ),
                      const SizedBox(width: 12),
                      Expanded(child: Text(s)),
                    ],
                  ),
                ),
              const SizedBox(height: 4),
              Text(l.withdrawShownOnce, style: theme.textTheme.bodySmall),
              const SizedBox(height: 18),
              Row(
                children: [
                  Expanded(
                    child: OutlinedButton(
                      key: const Key('withdraw-cancel'),
                      onPressed: busy ? null : onCancel,
                      child: FittedBox(fit: BoxFit.scaleDown, child: Text(l.withdrawCancel)),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: FilledButton(
                      key: const Key('withdraw-find'),
                      onPressed: () => context.push('/agents'),
                      child: FittedBox(fit: BoxFit.scaleDown, child: Text(l.withdrawFindAgent)),
                    ),
                  ),
                ],
              ),
            ] else
              FilledButton(key: const Key('withdraw-another'), onPressed: onAnother, child: Text(l.withdrawAnother)),
          ],
        ),
      ),
    );
  }
}

/// Agents and ATMs, by region, with a search.
class AgentsScreen extends ConsumerStatefulWidget {
  const AgentsScreen({super.key});

  @override
  ConsumerState<AgentsScreen> createState() => _AgentsScreenState();
}

class _AgentsScreenState extends ConsumerState<AgentsScreen> {
  final _search = TextEditingController();
  String _q = '';
  Timer? _debounce;

  @override
  void dispose() {
    _debounce?.cancel();
    _search.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final agents = ref.watch(agentsProvider(_q));
    return Scaffold(
      appBar: AppBar(title: Text(l.payTileAgents)),
      body: FormWidth(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 8),
              child: TextField(
                key: const Key('agents-search'),
                controller: _search,
                decoration: InputDecoration(prefixIcon: const Icon(Icons.search), hintText: l.agentsSearch),
                textInputAction: TextInputAction.search,
                onChanged: (v) {
                  _debounce?.cancel();
                  _debounce = Timer(const Duration(milliseconds: 300), () {
                    if (mounted) setState(() => _q = v.trim());
                  });
                },
              ),
            ),
            Expanded(
              child: AsyncView(
                value: agents,
                onRetry: () => ref.invalidate(agentsProvider(_q)),
                data: (list) {
                  if (list.isEmpty) return _NoAccount(text: l.agentsNone);
                  final regions = <String, List<CashAgent>>{};
                  for (final a in list) {
                    (regions[a.region] ??= []).add(a);
                  }
                  return ListView(
                    padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                    children: [
                      for (final MapEntry(key: region, value: places) in regions.entries) ...[
                        SectionTitle(region),
                        const SizedBox(height: 8),
                        SolidCard(
                          padding: const EdgeInsets.all(8),
                          child: Column(
                            children: [
                              for (final a in places)
                                BotTile(
                                  key: Key('agent-${a.id}'),
                                  icon: a.isAtm ? Icons.atm : Icons.storefront_outlined,
                                  title: a.name,
                                  subtitle: '${a.isAtm ? l.agentKindAtm : l.agentKindAgent} · ${a.area}',
                                ),
                            ],
                          ),
                        ),
                        const SizedBox(height: 18),
                      ],
                    ],
                  );
                },
              ),
            ),
          ],
        ),
      ),
    );
  }
}
