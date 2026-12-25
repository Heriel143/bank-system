part of 'pay_screens.dart';

// Cards: a virtual card for paying online, and a physical one for tills and
// ATMs, collected at a branch. The number shows for 30 seconds after the PIN
// or fingerprint, and is never kept. Freezing and switching things off take
// a tap; unfreezing and switching things on take the PIN.

/// Shilling accounts that can have cards.
List<Account> cardAccounts(List<Account> all) => [
  for (final a in all)
    if (a.status == 'active' && a.currency == 'TZS' && cardFee(a) != null) a,
];

/// Why a card payment was declined, in words.
String cardDeclineText(AppLocalizations l, String reason) => switch (reason) {
  'card_closed' => l.cardWhyClosed,
  'card_expired' => l.cardWhyExpired,
  'card_not_active' => l.cardWhyNotActive,
  'card_frozen' => l.cardWhyFrozen,
  'online_off' => l.cardWhyOnlineOff,
  'contactless_off' => l.cardWhyContactlessOff,
  'abroad_off' => l.cardWhyAbroadOff,
  'virtual_online_only' => l.cardWhyOnlineOnly,
  'cvv_wrong' => l.cardWhyCvv,
  'expiry_wrong' => l.cardWhyExpiry,
  'pin_required' => l.cardWhyPinNeeded,
  'pin_wrong' => l.cardWhyPin,
  'pin_blocked' => l.cardWhyPinBlocked,
  'insufficient_funds' => l.cardWhyFunds,
  'limit_exceeded' => l.cardWhyLimit,
  'risk_declined' => l.cardWhyRisk,
  _ => l.cardWhyOther,
};

class CardsScreen extends ConsumerStatefulWidget {
  const CardsScreen({super.key, this.cardId});

  /// The card to show first, from a note.
  final String? cardId;

  @override
  ConsumerState<CardsScreen> createState() => _CardsScreenState();
}

class _CardsScreenState extends ConsumerState<CardsScreen> {
  CardKind? _kind;
  String? _picked;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final cards = ref.watch(cardsProvider);
    return Scaffold(
      appBar: AppBar(
        title: Text(l.cardsTitle),
        actions: [
          IconButton(
            key: const Key('card-new'),
            tooltip: l.cardNewTitle,
            icon: const Icon(Icons.add),
            onPressed: () => context.push('/cards/new?kind=${(_kind ?? CardKind.virtual).wire}'),
          ),
        ],
      ),
      body: AsyncView(
        value: cards,
        onRetry: () => ref.invalidate(cardsProvider),
        data: (all) {
          final live = [
            for (final c in all)
              if (c.live) c,
          ];
          final from = widget.cardId == null ? null : live.where((c) => c.id == widget.cardId).firstOrNull;
          final kind = _kind ?? from?.kind ?? (live.isEmpty ? CardKind.virtual : live.first.kind);
          final mine = [
            for (final c in live)
              if (c.kind == kind) c,
          ];
          final card = mine.where((c) => c.id == (_picked ?? from?.id)).firstOrNull ?? mine.firstOrNull;
          return RefreshIndicator(
            onRefresh: () async {
              ref.invalidate(cardsProvider);
              if (card != null) ref.invalidate(cardProvider(card.id));
              await ref.read(cardsProvider.future);
            },
            child: FormWidth(
              child: ListView(
                padding: const EdgeInsets.fromLTRB(20, 4, 20, 32),
                children: [
                  SegmentedButton<CardKind>(
                    key: const Key('card-kind'),
                    showSelectedIcon: false,
                    segments: [
                      ButtonSegment(
                        value: CardKind.virtual,
                        label: Text(l.cardsVirtual, key: const Key('card-kind-virtual')),
                      ),
                      ButtonSegment(
                        value: CardKind.physical,
                        label: Text(l.cardsPhysical, key: const Key('card-kind-physical')),
                      ),
                    ],
                    selected: {kind},
                    onSelectionChanged: (s) => setState(() {
                      _kind = s.first;
                      _picked = null;
                    }),
                  ),
                  if (mine.length > 1) ...[
                    const SizedBox(height: 12),
                    Wrap(
                      spacing: 8,
                      children: [
                        for (final c in mine)
                          ChoiceChip(
                            key: Key('card-pick-${c.id}'),
                            label: Text('•••• ${c.last4}'),
                            selected: c.id == card?.id,
                            onSelected: (_) => setState(() => _picked = c.id),
                          ),
                      ],
                    ),
                  ],
                  const SizedBox(height: 16),
                  if (card == null) _NoCard(kind: kind) else _CardPanel(key: ValueKey(card.id), card: card),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}

/// No card of this kind yet: what one is, and getting it.
class _NoCard extends ConsumerWidget {
  const _NoCard({required this.kind});

  final CardKind kind;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final accounts = ref.watch(accountsProvider).value ?? const [];
    final fee = cardAccounts(accounts).map(cardFee).nonNulls.firstOrNull ?? cardTariff['SAV-TZS']!;
    final virtual = kind == CardKind.virtual;
    return SolidCard(
      key: const Key('card-none'),
      padding: const EdgeInsets.all(20),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Icon(virtual ? Icons.credit_card : Icons.contactless_outlined, size: 32),
          const SizedBox(height: 12),
          Text(virtual ? l.cardVirtualPitch : l.cardPhysicalPitch(formatMoney(fee, 'TZS'))),
          const SizedBox(height: 16),
          FilledButton(
            key: const Key('card-get'),
            onPressed: () => context.push('/cards/new?kind=${kind.wire}'),
            child: Text(virtual ? l.cardGetVirtual : l.cardOrderPhysical),
          ),
        ],
      ),
    );
  }
}

/// The card's face: BOT's mark, the kind, the number or its last four, the
/// name and expiry; frosted over when frozen.
class CardFace extends StatelessWidget {
  const CardFace({super.key, required this.card, this.details});

  final BankCard card;
  final CardDetails? details;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    const fg = BotTokens.paper;
    final mono = Theme.of(
      context,
    ).textTheme.titleMedium?.copyWith(color: fg, letterSpacing: 2, fontFeatures: const [FontFeature.tabularFigures()]);
    final small = Theme.of(context).textTheme.labelMedium?.copyWith(color: fg.withValues(alpha: 0.75));
    final d = details;
    return AspectRatio(
      aspectRatio: 1.586, // a card's own shape
      child: ClipRRect(
        borderRadius: BorderRadius.circular(BotTokens.radiusMd),
        child: Stack(
          fit: StackFit.expand,
          children: [
            DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: card.physical
                      ? const [BotTokens.ink, Color(0xFF3A2A22)]
                      : const [Color(0xFF2A2230), BotTokens.ink],
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.all(20),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Text.rich(
                        TextSpan(
                          text: 'BOT',
                          children: const [
                            TextSpan(
                              text: '.',
                              style: TextStyle(color: BotTokens.ember),
                            ),
                          ],
                        ),
                        style: Theme.of(context).textTheme.titleLarge?.copyWith(color: fg, fontWeight: FontWeight.w800),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Text(
                          card.physical ? l.cardDebitPhysical : l.cardDebitVirtual,
                          style: small,
                          textAlign: TextAlign.end,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ],
                  ),
                  const Spacer(),
                  FittedBox(
                    fit: BoxFit.scaleDown,
                    alignment: Alignment.centerLeft,
                    child: Text(
                      d == null ? '•••• •••• •••• ${card.last4}' : d.grouped,
                      key: const Key('card-number'),
                      style: mono,
                    ),
                  ),
                  const SizedBox(height: 12),
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.end,
                    children: [
                      Expanded(
                        child: Text(card.name, style: small, overflow: TextOverflow.ellipsis),
                      ),
                      Text(card.expiry, style: small),
                      if (d != null) ...[
                        const SizedBox(width: 16),
                        Text('CVV ${d.cvv}', key: const Key('card-cvv'), style: small),
                      ],
                    ],
                  ),
                ],
              ),
            ),
            if (card.frozen)
              ColoredBox(
                key: const Key('card-frozen'),
                color: const Color(0xCCBFD8E6),
                child: Center(
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Icon(Icons.ac_unit, color: BotTokens.ink),
                      const SizedBox(width: 8),
                      Text(
                        l.cardFrozen,
                        style: Theme.of(
                          context,
                        ).textTheme.titleMedium?.copyWith(color: BotTokens.ink, fontWeight: FontWeight.w700),
                      ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// One round action under the card.
class _CardAction extends StatelessWidget {
  const _CardAction({required this.id, required this.icon, required this.label, required this.onTap});

  final String id;
  final IconData icon;
  final String label;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Expanded(
      child: InkWell(
        key: Key(id),
        borderRadius: BorderRadius.circular(BotTokens.radiusSm),
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 8),
          child: Column(
            children: [
              CircleAvatar(
                radius: 24,
                backgroundColor: theme.colorScheme.surfaceContainerHighest,
                child: Icon(icon, color: theme.colorScheme.onSurface),
              ),
              const SizedBox(height: 6),
              Text(label, textAlign: TextAlign.center, style: theme.textTheme.labelMedium),
            ],
          ),
        ),
      ),
    );
  }
}

/// A card, with what can be done to it, today's spend and its activity.
class _CardPanel extends ConsumerStatefulWidget {
  const _CardPanel({super.key, required this.card});

  final BankCard card;

  @override
  ConsumerState<_CardPanel> createState() => _CardPanelState();
}

class _CardPanelState extends ConsumerState<_CardPanel> with WidgetsBindingObserver {
  static const _showFor = Duration(seconds: 30);

  /// The card as last set here, ahead of the server's answer.
  BankCard? _mine;
  CardDetails? _details;
  Timer? _hide;
  bool _busy = false;
  final _replace = _Attempt();

  BankCard get _card => _mine ?? widget.card;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didUpdateWidget(_CardPanel old) {
    super.didUpdateWidget(old);
    if (!_busy) _mine = null; // the server's answer is in
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _hide?.cancel();
    super.dispose();
  }

  // The number goes when the app does.
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) _hideDetails();
  }

  void _hideDetails() {
    _hide?.cancel();
    if (_details != null && mounted) setState(() => _details = null);
  }

  void _say(String text) => ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(text)));

  Future<void> _reveal() async {
    if (_details != null) return _hideDetails();
    final l = context.l10n;
    final token = await askToConfirm(context, title: l.cardRevealTitle);
    if (token == null || !mounted) return;
    try {
      final d = await ref.read(apiProvider).revealCard(_card.id, confirmToken: token);
      if (!mounted) return;
      setState(() => _details = d);
      _hide?.cancel();
      _hide = Timer(_showFor, _hideDetails);
    } on ApiException catch (e) {
      if (mounted) _say(errorText(l, e));
    }
  }

  /// Saves one change at once, as if it worked; puts it back if it didn't.
  /// Turning anything on, or unfreezing, asks for the PIN first.
  Future<void> _set({bool? frozen, bool? online, bool? contactless, bool? abroad}) async {
    final l = context.l10n;
    final before = _card;
    final on = frozen == false || online == true || contactless == true || abroad == true;
    String? token;
    if (on) {
      token = await askToConfirm(context, title: frozen == false ? l.cardUnfreezeTitle : l.cardSwitchOnTitle);
      if (token == null || !mounted) return;
    }
    setState(() {
      _busy = true;
      _mine = before.copyWith(frozen: frozen, online: online, contactless: contactless, abroad: abroad);
    });
    try {
      final c = await ref
          .read(apiProvider)
          .setCardControls(
            before.id,
            frozen: frozen,
            online: online,
            contactless: contactless,
            abroad: abroad,
            confirmToken: token,
          );
      if (!mounted) return;
      setState(() => _mine = c);
      ref.invalidate(cardsProvider);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() => _mine = before);
      _say(errorText(l, e));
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
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.cardKeep)),
          FilledButton(key: yesKey, onPressed: () => Navigator.pop(context, true), child: Text(yes)),
        ],
      ),
    );
    return ok == true && mounted;
  }

  Future<void> _replaceCard() async {
    final l = context.l10n;
    final c = _card;
    if (_replace.key == null) {
      final text = c.physical ? l.cardReplaceAskPhysical(c.branch, formatMoney(c.fee, 'TZS')) : l.cardReplaceAsk;
      if (!await _ask(text, l.cardReplace, const Key('card-replace-yes'))) return;
      _replace.key = newIdempotencyKey();
    }
    if (!mounted) return;
    final token = await askToConfirm(context, title: l.cardReplace);
    if (token == null || !mounted) return;
    try {
      await ref.read(apiProvider).replaceCard(c.id, idempotencyKey: _replace.key!, confirmToken: token);
      _replace.reset();
      if (!mounted) return;
      ref.invalidate(cardsProvider);
      ref.invalidate(accountsProvider);
      _say(l.cardReplaced);
    } on ApiException catch (e) {
      if (mounted) _say(errorText(l, e));
    }
  }

  Future<void> _cancel() async {
    final l = context.l10n;
    if (!await _ask(l.cardCancelAsk(_card.last4), l.cardCancel, const Key('card-cancel-yes'))) return;
    try {
      await ref.read(apiProvider).cancelCard(_card.id);
      if (!mounted) return;
      ref.invalidate(cardsProvider);
      _say(l.cardCancelled);
    } on ApiException catch (e) {
      if (mounted) _say(errorText(l, e));
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final c = _card;
    final view = ref.watch(cardProvider(c.id));
    final active = c.status == CardStatus.active;
    final when = c.readyOn == null ? '' : DateFormat.MMMd(locale).format(c.readyOn!);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        CardFace(card: c, details: _details),
        if (_details != null) ...[
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(child: Text(l.cardHidesSoon, style: theme.textTheme.bodySmall)),
              TextButton.icon(
                key: const Key('card-copy'),
                icon: const Icon(Icons.copy, size: 18),
                label: Text(l.cardCopyNumber),
                onPressed: () async {
                  await Clipboard.setData(ClipboardData(text: _details!.pan));
                  if (mounted) _say(l.cardNumberCopied);
                },
              ),
            ],
          ),
        ],
        const SizedBox(height: 16),
        if (c.status == CardStatus.ordered)
          SolidCard(
            key: const Key('card-ordered'),
            child: Row(
              children: [
                StatusPill(l.cardStatusOrdered, tone: PillTone.peach),
                const SizedBox(width: 12),
                Expanded(child: Text(l.cardOrdered(c.branch, when))),
              ],
            ),
          ),
        if (c.status == CardStatus.ready) ...[
          SolidCard(
            key: const Key('card-ready'),
            child: Row(
              children: [
                StatusPill(l.cardStatusReady),
                const SizedBox(width: 12),
                Expanded(child: Text(l.cardReadyAt(c.branch))),
              ],
            ),
          ),
          const SizedBox(height: 12),
          FilledButton(
            key: const Key('card-activate'),
            onPressed: () => context.push('/cards/${c.id}/activate'),
            child: Text(l.cardActivate),
          ),
        ],
        if (active) ...[
          Row(
            children: [
              _CardAction(
                id: 'card-reveal',
                icon: _details == null ? Icons.visibility_outlined : Icons.visibility_off_outlined,
                label: _details == null ? l.cardShowDetails : l.cardHideDetails,
                onTap: _reveal,
              ),
              if (c.physical)
                _CardAction(
                  id: 'card-pin',
                  icon: Icons.pin_outlined,
                  label: l.cardChangePin,
                  onTap: () => context.push('/cards/${c.id}/pin'),
                )
              else
                _CardAction(id: 'card-replace', icon: Icons.autorenew, label: l.cardReplace, onTap: _replaceCard),
              _CardAction(
                id: 'card-freeze',
                icon: c.frozen ? Icons.lock_open : Icons.ac_unit,
                label: c.frozen ? l.cardUnfreeze : l.cardFreeze,
                onTap: _busy ? null : () => _set(frozen: !c.frozen),
              ),
            ],
          ),
          if (c.pinBlocked) ...[
            const SizedBox(height: 8),
            NoticeCard(key: const Key('card-pin-blocked'), text: l.cardPinBlockedNote, icon: Icons.lock_outline),
          ],
          const SizedBox(height: 12),
          SolidCard(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: Column(
              children: [
                SwitchListTile(
                  key: const Key('card-online'),
                  secondary: const Icon(Icons.language),
                  title: Text(l.cardOnline),
                  value: c.online,
                  onChanged: _busy ? null : (v) => _set(online: v),
                ),
                if (c.physical)
                  SwitchListTile(
                    key: const Key('card-contactless'),
                    secondary: const Icon(Icons.contactless_outlined),
                    title: Text(l.cardContactless),
                    value: c.contactless,
                    onChanged: _busy ? null : (v) => _set(contactless: v),
                  ),
                SwitchListTile(
                  key: const Key('card-abroad'),
                  secondary: const Icon(Icons.flight_takeoff),
                  title: Text(l.cardAbroad),
                  value: c.abroad,
                  onChanged: _busy ? null : (v) => _set(abroad: v),
                ),
              ],
            ),
          ),
        ],
        ...switch (view) {
          AsyncData(:final value) => _spendAndActivity(value, active),
          AsyncError(:final error) => [const SizedBox(height: 12), NoticeCard(text: errorText(l, error))],
          _ => [
            const Padding(
              padding: EdgeInsets.all(24),
              child: Center(child: CircularProgressIndicator()),
            ),
          ],
        },
        const SizedBox(height: 24),
        TextButton(key: const Key('card-cancel'), onPressed: _cancel, child: Text(l.cardCancel)),
      ],
    );
  }

  List<Widget> _spendAndActivity(CardView v, bool active) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final c = _card;
    return [
      if (active) ...[
        const SizedBox(height: 12),
        SolidCard(
          key: const Key('card-spent'),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(child: Text(l.cardSpentToday, style: theme.textTheme.titleSmall)),
                  TextButton(
                    key: const Key('card-limit'),
                    onPressed: () => context.push('/limits?account=${c.accountId}'),
                    child: Text(l.cardChangeLimit),
                  ),
                ],
              ),
              Text(
                l.cardSpentOf(formatMoney(v.spentToday, 'TZS'), formatMoney(v.dailyLimit, 'TZS')),
                style: theme.textTheme.bodyMedium,
              ),
              const SizedBox(height: 8),
              ClipRRect(
                borderRadius: BorderRadius.circular(4),
                child: LinearProgressIndicator(
                  minHeight: 6,
                  value: v.dailyLimit <= 0 ? 0 : (v.spentToday / v.dailyLimit).clamp(0, 1).toDouble(),
                ),
              ),
            ],
          ),
        ),
      ],
      const SizedBox(height: 14),
      SectionTitle(l.cardActivity),
      const SizedBox(height: 8),
      SolidCard(
        padding: const EdgeInsets.all(8),
        child: v.activity.isEmpty
            ? Padding(padding: const EdgeInsets.all(12), child: Text(l.cardNoActivity))
            : Column(
                children: [
                  for (final p in [...v.activity.where((p) => p.pending), ...v.activity.where((p) => !p.pending)])
                    _activityTile(l, locale, p),
                ],
              ),
      ),
    ];
  }

  Widget _activityTile(AppLocalizations l, String locale, CardPayment p) {
    final date = DateFormat.MMMd(locale).add_Hm().format(p.createdAt.toLocal());
    final abroad = p.shopCurrency != p.currency && p.shopAmount > 0 ? formatMoney(p.shopAmount, p.shopCurrency) : null;
    final money = p.refund ? '+${formatMoney(p.amount, p.currency)}' : formatMoney(p.shown, p.currency);
    final StatusPill? pill = p.pending
        ? StatusPill(l.cardPending, tone: PillTone.peach)
        : p.declined
        ? StatusPill(l.cardDeclined, tone: PillTone.lilac)
        : p.released
        ? StatusPill(l.cardReleased, tone: PillTone.lilac)
        : null;
    return BotTile(
      key: Key('card-payment-${p.id}'),
      icon: p.refund
          ? Icons.undo
          : p.entry == 'atm'
          ? Icons.local_atm
          : p.entry == 'online'
          ? Icons.language
          : Icons.storefront_outlined,
      title: p.refund ? '${l.cardRefund} · ${p.merchant}' : p.merchant,
      subtitle: [date, ?abroad, if (p.declined) cardDeclineText(l, p.reason)].join(' · '),
      trailing: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          Text(
            money,
            style: TextStyle(
              decoration: p.declined || p.released ? TextDecoration.lineThrough : null,
              color: p.refund ? context.bot.moneyIn : null,
            ),
          ),
          ?pill,
        ],
      ),
    );
  }
}

/// Getting a card: the kind, the account, and for a physical one the branch
/// and fee. Then the PIN or fingerprint.
class NewCardScreen extends ConsumerStatefulWidget {
  const NewCardScreen({super.key, this.kind = CardKind.virtual});

  final CardKind kind;

  @override
  ConsumerState<NewCardScreen> createState() => _NewCardScreenState();
}

class _NewCardScreenState extends ConsumerState<NewCardScreen> {
  late CardKind _kind = widget.kind;
  String? _accountId, _branchId;
  bool _busy = false;
  Object? _error;
  final _attempt = _Attempt();

  Future<void> _go(Account from, Branch? branch) async {
    final l = context.l10n;
    if (_busy) return;
    final physical = _kind == CardKind.physical;
    final fee = physical ? (cardFee(from) ?? 0) : 0;
    setState(() => _error = null);
    try {
      final c = await _pay<BankCard>(
        context,
        _attempt,
        title: physical ? l.cardOrderPhysical : l.cardGetVirtual,
        amount: fee,
        currency: 'TZS',
        rows: [
          (l.cardNewAccount, '${from.product.name} · ${from.accountNumber}'),
          if (physical && branch != null) (l.cardNewBranch, branch.name),
          if (physical) (l.cardNewReadyIn, l.cardNewTwoDays),
          (l.cardNewFee, fee == 0 ? l.cardNewFree : formatMoney(fee, 'TZS')),
        ],
        confirmLabel: physical ? l.cardNewOrder : l.cardNewGet,
        send: (key, token) {
          setState(() => _busy = true);
          return ref
              .read(apiProvider)
              .newCard(
                accountId: from.id,
                kind: _kind,
                branchId: physical ? branch?.id : null,
                idempotencyKey: key,
                confirmToken: token,
              );
        },
      );
      if (c == null || !mounted) return;
      _attempt.reset();
      ref.invalidate(cardsProvider);
      ref.invalidate(accountsProvider);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(c.physical ? l.cardOrderedDone(c.branch) : l.cardNewDone(c.last4))));
      context.pop();
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final accounts = ref.watch(accountsProvider);
    final branches = ref.watch(branchesProvider).value ?? const <Branch>[];
    return Scaffold(
      appBar: AppBar(title: Text(l.cardNewTitle)),
      body: AsyncView(
        value: accounts,
        onRetry: () => ref.invalidate(accountsProvider),
        data: (all) {
          final mine = cardAccounts(all);
          if (mine.isEmpty) return _NoAccount(text: l.cardNewNoAccount);
          final from = mine.firstWhere((a) => a.id == _accountId, orElse: () => mine.first);
          final branch = branches.where((b) => b.id == _branchId).firstOrNull ?? branches.firstOrNull;
          final physical = _kind == CardKind.physical;
          final fee = physical ? (cardFee(from) ?? 0) : 0;
          return FormWidth(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(20, 8, 20, 32),
              children: [
                SegmentedButton<CardKind>(
                  key: const Key('new-card-kind'),
                  showSelectedIcon: false,
                  segments: [
                    ButtonSegment(value: CardKind.virtual, label: Text(l.cardsVirtual)),
                    ButtonSegment(value: CardKind.physical, label: Text(l.cardsPhysical)),
                  ],
                  selected: {_kind},
                  onSelectionChanged: (s) => setState(() {
                    _kind = s.first;
                    _attempt.reset();
                  }),
                ),
                const SizedBox(height: 12),
                Text(physical ? l.cardPhysicalPitch(formatMoney(cardFee(from) ?? 0, 'TZS')) : l.cardVirtualPitch),
                const SizedBox(height: 20),
                _PayFrom(
                  accounts: mine,
                  value: from.id,
                  onChanged: (id) => setState(() {
                    _accountId = id;
                    _attempt.reset();
                  }),
                ),
                if (physical && branch != null) ...[
                  const SizedBox(height: 16),
                  DropdownButtonFormField<String>(
                    key: const Key('new-card-branch'),
                    initialValue: branch.id,
                    isExpanded: true,
                    decoration: InputDecoration(labelText: l.cardNewBranch),
                    items: [
                      for (final b in branches)
                        DropdownMenuItem(
                          value: b.id,
                          child: Text(b.name, overflow: TextOverflow.ellipsis),
                        ),
                    ],
                    onChanged: (id) => setState(() {
                      _branchId = id;
                      _attempt.reset();
                    }),
                  ),
                ],
                const SizedBox(height: 16),
                Row(
                  children: [
                    Expanded(child: Text(l.cardNewFee)),
                    Text(
                      fee == 0 ? l.cardNewFree : formatMoney(fee, 'TZS'),
                      key: const Key('new-card-fee'),
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                  ],
                ),
                if (_error != null) ...[const SizedBox(height: 12), NoticeCard(text: errorText(l, _error!))],
                const SizedBox(height: 20),
                BusyButton(
                  key: const Key('new-card-go'),
                  label: physical ? l.cardNewOrder : l.cardNewGet,
                  busy: _busy,
                  onPressed: physical && branch == null ? null : () => _go(from, branch),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}

/// A card PIN, twice; and for switching a card on, its last four first.
class CardPinScreen extends ConsumerStatefulWidget {
  const CardPinScreen({super.key, required this.id, this.activate = false});

  final String id;

  /// Switching on a physical card: the last four digits, then its PIN.
  final bool activate;

  @override
  ConsumerState<CardPinScreen> createState() => _CardPinScreenState();
}

class _CardPinScreenState extends ConsumerState<CardPinScreen> {
  final _form = GlobalKey<FormState>();
  final _last4 = TextEditingController();
  final _pin = TextEditingController();
  final _again = TextEditingController();
  bool _busy = false;
  Map<String, String> _fieldErrors = {};
  Object? _error;

  @override
  void dispose() {
    _last4.dispose();
    _pin.dispose();
    _again.dispose();
    super.dispose();
  }

  String? _fourDigits(String? v, String field) {
    final l = context.l10n;
    if (_fieldErrors[field] case final e?) return e;
    if (!RegExp(r'^\d{4}$').hasMatch(v ?? '')) return l.cardPinDigits;
    return null;
  }

  Future<void> _save() async {
    final l = context.l10n;
    setState(() {
      _fieldErrors = {};
      _error = null;
    });
    if (!_form.currentState!.validate() || _busy) return;
    final token = await askToConfirm(context, title: widget.activate ? l.cardActivate : l.cardPinTitle);
    if (token == null || !mounted) return;
    setState(() => _busy = true);
    try {
      final api = ref.read(apiProvider);
      if (widget.activate) {
        await api.activateCard(widget.id, last4: _last4.text, pin: _pin.text, confirmToken: token);
      } else {
        await api.setCardPin(widget.id, pin: _pin.text, confirmToken: token);
      }
      if (!mounted) return;
      ref.invalidate(cardsProvider);
      ref.invalidate(cardProvider(widget.id));
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(widget.activate ? l.cardActivated : l.cardPinSaved)));
      context.pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      final s = _split(l, e, {'pin', 'last4'});
      setState(() {
        _fieldErrors = s.fields;
        _error = e.code == 'last4_wrong' ? null : s.other;
        if (e.code == 'last4_wrong') _fieldErrors = {'last4': l.errLast4Wrong};
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    Widget digits(Key key, TextEditingController c, String label, String field, {bool hide = true}) => TextFormField(
      key: key,
      controller: c,
      obscureText: hide,
      keyboardType: TextInputType.number,
      maxLength: 4,
      inputFormatters: [FilteringTextInputFormatter.digitsOnly],
      decoration: InputDecoration(labelText: label, counterText: ''),
      onChanged: (_) => _fieldErrors.containsKey(field) ? setState(() => _fieldErrors.remove(field)) : null,
      validator: (v) => _fourDigits(v, field),
    );
    return Scaffold(
      appBar: AppBar(title: Text(widget.activate ? l.cardActivate : l.cardPinTitle)),
      body: FormWidth(
        child: Form(
          key: _form,
          child: ListView(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 32),
            children: [
              Text(widget.activate ? l.cardActivateBody : l.cardPinBody),
              const SizedBox(height: 20),
              if (widget.activate) ...[
                digits(const Key('card-last4'), _last4, l.cardLast4, 'last4', hide: false),
                const SizedBox(height: 16),
              ],
              digits(const Key('card-pin-1'), _pin, l.cardNewPin, 'pin'),
              const SizedBox(height: 16),
              TextFormField(
                key: const Key('card-pin-2'),
                controller: _again,
                obscureText: true,
                keyboardType: TextInputType.number,
                maxLength: 4,
                inputFormatters: [FilteringTextInputFormatter.digitsOnly],
                decoration: InputDecoration(labelText: l.cardRepeatPin, counterText: ''),
                validator: (v) => v != _pin.text ? l.cardPinMismatch : null,
              ),
              if (_error != null) ...[const SizedBox(height: 12), NoticeCard(text: errorText(l, _error!))],
              const SizedBox(height: 24),
              BusyButton(
                key: const Key('card-pin-go'),
                label: widget.activate ? l.cardActivate : l.cardPinSave,
                busy: _busy,
                onPressed: _save,
              ),
            ],
          ),
        ),
      ),
    );
  }
}
