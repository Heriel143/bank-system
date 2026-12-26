import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../l10n/gen/app_localizations.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../util/idempotency.dart';
import '../util/money.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';
import 'pay_screens.dart' show paymentStatusText;

/// Help and support: a chat with BOT Assistant, which reads the customer's
/// own accounts to answer, and hands the chat to a person when it can't.
class SupportScreen extends ConsumerStatefulWidget {
  const SupportScreen({super.key, this.pollEvery = const Duration(seconds: 20)});

  /// How often to look for a person's reply, while one has the chat.
  final Duration pollEvery;

  @override
  ConsumerState<SupportScreen> createState() => _SupportScreenState();
}

class _SupportScreenState extends ConsumerState<SupportScreen> {
  final _input = TextEditingController();
  Conversation? _chat;
  Object? _loadError;
  List<ChatMessage> _messages = [];
  Timer? _poll;

  // The answer on its way.
  bool _busy = false;
  String _status = '';
  String _live = '';
  final _liveCards = <ChatCard>[];
  final _liveActions = <ChatAction>[];

  /// The model is resting: offer a person instead.
  bool _resting = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _load());
  }

  @override
  void dispose() {
    _poll?.cancel();
    _input.dispose();
    super.dispose();
  }

  String get _language => Localizations.localeOf(context).languageCode == 'sw' ? 'sw' : 'en';

  Future<void> _load() async {
    try {
      final chat = await ref.read(apiProvider).startChat(_language);
      if (mounted) _show(chat);
    } catch (e) {
      if (mounted) setState(() => _loadError = e);
    }
  }

  void _show(Conversation chat) {
    setState(() {
      _chat = chat;
      _loadError = null;
      _messages = List.of(chat.messages);
      _resting = !chat.modelReady && !chat.withPerson;
    });
    _poll?.cancel();
    if (chat.withPerson) {
      _poll = Timer.periodic(widget.pollEvery, (_) async {
        if (_busy) return;
        try {
          final now = await ref.read(apiProvider).startChat(_language);
          if (mounted && now.messages.length != _messages.length) _show(now);
        } on Object {
          // Next time.
        }
      });
    }
  }

  Future<void> _send(String raw) async {
    final chat = _chat;
    final text = raw.trim();
    if (chat == null || text.isEmpty || _busy) return;
    final l = context.l10n;
    if (looksSecret(text)) {
      final go = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          icon: const Icon(Icons.shield_outlined),
          title: Text(l.secretTitle),
          content: Text(l.secretBody),
          actions: [
            TextButton(
              key: const Key('secret-edit'),
              onPressed: () => Navigator.pop(context, false),
              child: Text(l.secretEdit),
            ),
            TextButton(
              key: const Key('secret-send'),
              onPressed: () => Navigator.pop(context, true),
              child: Text(l.secretSendAnyway),
            ),
          ],
        ),
      );
      if (go != true || !mounted) return;
    }
    final mine = ChatMessage(id: '', role: ChatRole.customer, text: text, at: DateTime.now());
    setState(() {
      _input.clear();
      _messages.add(mine);
      _busy = true;
      _status = '';
      _live = '';
      _liveCards.clear();
      _liveActions.clear();
    });
    var sent = mine;
    void swap(ChatMessage kept) {
      final i = _messages.indexOf(sent);
      if (i >= 0) _messages[i] = kept;
      sent = kept;
    }

    try {
      await for (final e in ref.read(apiProvider).sendChat(chat.id, text, idempotencyKey: newIdempotencyKey())) {
        if (!mounted) return;
        setState(() {
          switch (e) {
            case ChatStarted(:final message):
              swap(message);
            case ChatStatus(:final text):
              _status = text;
            case ChatDelta(:final text):
              _live += text;
            case ChatReplace(:final text):
              _live = text;
            case ChatCardEvent(:final card):
              _liveCards.add(card);
            case ChatActionEvent(:final action):
              _liveActions.add(action);
            case ChatDone(:final message, :final toPerson):
              if (toPerson || message.role == ChatRole.customer) {
                swap(message);
              } else {
                _messages.add(message);
              }
            case ChatFailed(:final code):
              if (code == 'model_unavailable') _resting = true;
          }
        });
      }
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _messages.remove(sent);
        if (_input.text.isEmpty) _input.text = text;
        if (e.code == 'model_unavailable') _resting = true;
      });
      if (e.code == 'conversation_closed') {
        unawaited(_load());
      } else if (e.code != 'model_unavailable') {
        showError(context, e);
      }
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
          _status = '';
          _live = '';
          _liveCards.clear();
          _liveActions.clear();
        });
      }
    }
  }

  Future<void> _person({required bool ask}) async {
    final chat = _chat;
    if (chat == null || _busy) return;
    final api = ref.read(apiProvider);
    try {
      final next = ask ? await api.askPerson(chat.id) : await api.endPerson(chat.id);
      if (mounted) _show(next);
    } catch (e) {
      if (mounted) showError(context, e);
    }
  }

  Future<void> _startOver() async {
    final chat = _chat;
    if (chat == null || _busy) return;
    try {
      await ref.read(apiProvider).closeChat(chat.id);
      if (!mounted) return;
      setState(() => _chat = null);
      await _load();
    } catch (e) {
      if (mounted) showError(context, e);
    }
  }

  /// Opens the app's own screen for an action: anything that changes
  /// something happens there, with its usual PIN.
  void _act(ChatAction a) {
    final t = a.target;
    switch (a.kind) {
      case 'open_loan' when t.isNotEmpty:
        context.push('/loans/$t');
      case 'pay_loan' when t.isNotEmpty:
        context.push('/loans/$t/repay');
      case 'open_card' || 'freeze_card':
        context.push(t.isEmpty ? '/cards' : '/cards?card=$t');
      case 'open_statement' when t.isNotEmpty:
        context.push('/accounts/$t/statement');
      case 'set_limits':
        context.push(t.isEmpty ? '/limits' : '/limits?account=$t');
      case 'send_money':
        context.push('/send');
      case 'pay_bill':
        context.go('/pay');
      case 'withdraw':
        context.push('/withdraw');
      case 'talk_to_person':
        _person(ask: true);
    }
  }

  void _openCard(ChatCard c) {
    switch (c.kind) {
      case 'loan':
        context.push('/loans/${c.id}');
      case 'card':
        context.push('/cards?card=${c.id}');
      case 'payment':
        context.push('/payments/${c.id}');
      case 'account':
        context.push('/accounts/${c.id}');
      case 'transaction':
        final account = c.data['account_id'];
        if (account is String && account.isNotEmpty) context.push('/accounts/$account');
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final chat = _chat;
    final withPerson = chat?.withPerson ?? false;
    return Scaffold(
      appBar: AppBar(
        titleSpacing: 0,
        title: _Header(withPerson: withPerson),
        actions: [
          if (chat != null)
            Padding(
              padding: const EdgeInsets.only(right: 4),
              child: withPerson
                  ? OutlinedButton(
                      key: const Key('support-back'),
                      style: _compact,
                      onPressed: _busy ? null : () => _person(ask: false),
                      child: Text(l.backToAssistant),
                    )
                  : OutlinedButton.icon(
                      key: const Key('support-person'),
                      style: _compact,
                      onPressed: _busy ? null : () => _person(ask: true),
                      icon: const Icon(Icons.person_outline, size: 18),
                      label: Text(l.personButton),
                    ),
            ),
          if (chat != null)
            PopupMenuButton<String>(
              key: const Key('support-menu'),
              onSelected: (_) => _startOver(),
              itemBuilder: (_) => [
                PopupMenuItem(key: const Key('support-start-over'), value: 'new', child: Text(l.chatStartOver)),
              ],
            ),
        ],
      ),
      body: FormWidth(
        child: switch ((chat, _loadError)) {
          (null, final Object e) => ErrorPanel(
            error: e,
            onRetry: () {
              setState(() => _loadError = null);
              _load();
            },
          ),
          (null, _) => const Center(child: CircularProgressIndicator()),
          (final Conversation c, _) => Column(
            children: [
              Expanded(child: _thread(c)),
              _Composer(
                controller: _input,
                busy: _busy,
                hint: c.withPerson ? l.chatHintPerson : l.chatHint,
                onSend: () => _send(_input.text),
              ),
            ],
          ),
        },
      ),
    );
  }

  Widget _thread(Conversation c) {
    final l = context.l10n;
    // The last answer's buttons, while it's the last word.
    final lastAssistant = _messages.isNotEmpty && _messages.last.role == ChatRole.assistant ? _messages.last : null;
    final starters = !_busy && !c.withPerson && _messages.every((m) => m.role != ChatRole.customer);
    final items = <Widget>[
      const _PinBanner(),
      for (final m in _messages) ...[
        _Bubble(message: m),
        for (final card in m.cards) _ChatCardView(card: card, onTap: () => _openCard(card)),
        if (identical(m, lastAssistant) && m.actions.isNotEmpty) _Chips(actions: m.actions, onTap: _act),
      ],
      if (_busy && !c.withPerson) ...[
        _Bubble(
          message: ChatMessage(id: 'live', role: ChatRole.assistant, text: _live, at: DateTime.now()),
          typing: true,
          status: _status.isEmpty ? l.chatThinking : _status,
        ),
        for (final card in _liveCards) _ChatCardView(card: card, onTap: () => _openCard(card)),
        if (_liveActions.isNotEmpty) _Chips(actions: _liveActions, onTap: _act),
      ],
      if (_resting && !c.withPerson)
        Padding(
          key: const Key('support-resting'),
          padding: const EdgeInsets.symmetric(vertical: 8),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              NoticeCard(text: l.assistantResting, icon: Icons.bedtime_outlined, error: false),
              const SizedBox(height: 8),
              FilledButton.icon(
                key: const Key('support-resting-person'),
                onPressed: () => _person(ask: true),
                icon: const Icon(Icons.person_outline),
                label: Text(l.talkToPerson),
              ),
            ],
          ),
        ),
      if (starters)
        Padding(
          padding: const EdgeInsets.only(top: 4),
          child: Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final (i, s) in [l.starterWhyTaken, l.starterDeclined, l.starterSchedule, l.starterFees].indexed)
                ActionChip(key: Key('support-starter-$i'), label: Text(s), onPressed: () => _send(s)),
            ],
          ),
        ),
    ];
    // Reversed, so the newest stays in view as the answer grows.
    return ListView(
      key: const Key('support-thread'),
      reverse: true,
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
      children: items.reversed.toList(),
    );
  }
}

final _compact = OutlinedButton.styleFrom(
  visualDensity: VisualDensity.compact,
  padding: const EdgeInsets.symmetric(horizontal: 12),
  minimumSize: const Size(0, 36),
);

/// Whether [text] looks like a PIN or a card number: worth a second look
/// before it's sent. The bank hides those digits anyway.
bool looksSecret(String text) {
  if (RegExp(r'^\s*\d{4,6}\s*$').hasMatch(text)) return true;
  if (RegExp(
    r'(pin|nenosiri|password|passcode|cvv|otp|code|msimbo|namba ya siri)\D{0,24}\d{3,6}\b',
    caseSensitive: false,
  ).hasMatch(text)) {
    return true;
  }
  for (final m in RegExp(r'\d[\d -]{10,22}\d').allMatches(text)) {
    final digits = m.group(0)!.replaceAll(RegExp(r'\D'), '');
    if (digits.length >= 12 && digits.length <= 19 && digits[0] != '0' && _luhn(digits)) return true;
  }
  return false;
}

bool _luhn(String digits) {
  var sum = 0;
  for (var i = 0; i < digits.length; i++) {
    var d = digits.codeUnitAt(digits.length - 1 - i) - 48;
    if (i.isOdd) {
      d *= 2;
      if (d > 9) d -= 9;
    }
    sum += d;
  }
  return sum % 10 == 0;
}

/// The model writes plain text, mostly: drop the markdown it slips in.
String plainText(String s) => s.replaceAll('**', '').replaceAll('__', '');

class _Header extends StatelessWidget {
  const _Header({required this.withPerson});

  final bool withPerson;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    return LayoutBuilder(
      builder: (context, box) => Row(
        children: [
          // On a narrow phone, the words matter more than the mark.
          if (box.maxWidth >= 170) ...[
            Container(
              width: 36,
              height: 36,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(BotTokens.radiusSm),
                gradient: const LinearGradient(
                  colors: [BotTokens.peach, BotTokens.lilac],
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                ),
              ),
              child: Text(
                'B',
                style: theme.textTheme.titleMedium?.copyWith(color: BotTokens.ink, fontWeight: FontWeight.w800),
              ),
            ),
            const SizedBox(width: 10),
          ],
          Flexible(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Flexible(
                      child: Text(
                        l.botAssistant,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
                      ),
                    ),
                    // With a person, the line below says so: room for the title.
                    if (!withPerson) ...[const SizedBox(width: 6), _TinyPill(l.aiPill)],
                  ],
                ),
                Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Container(
                      width: 7,
                      height: 7,
                      decoration: BoxDecoration(color: context.bot.moneyIn, shape: BoxShape.circle),
                    ),
                    const SizedBox(width: 5),
                    Flexible(
                      child: Text(
                        withPerson ? l.withPersonSubtitle : l.aiCanMistake,
                        key: const Key('support-subtitle'),
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _TinyPill extends StatelessWidget {
  const _TinyPill(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    final c = context.bot.lilac;
    return DecoratedBox(
      decoration: ShapeDecoration(color: c.background, shape: const StadiumBorder()),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
        child: Text(
          text,
          style: Theme.of(context).textTheme.labelSmall?.copyWith(color: c.foreground, fontWeight: FontWeight.w700),
        ),
      ),
    );
  }
}

class _PinBanner extends StatelessWidget {
  const _PinBanner();

  @override
  Widget build(BuildContext context) {
    final c = context.bot.peach;
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: DecoratedBox(
        key: const Key('support-pin-banner'),
        decoration: BoxDecoration(color: c.background, borderRadius: BorderRadius.circular(BotTokens.radiusSm)),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          child: Row(
            children: [
              Icon(Icons.shield_outlined, size: 18, color: c.foreground),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  context.l10n.pinBanner,
                  style: Theme.of(context).textTheme.bodySmall?.copyWith(color: c.foreground),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _Bubble extends StatelessWidget {
  const _Bubble({required this.message, this.typing = false, this.status = ''});

  final ChatMessage message;
  final bool typing;
  final String status;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final m = message;
    if (m.role == ChatRole.system) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 24),
        child: Text(
          m.text,
          textAlign: TextAlign.center,
          style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
        ),
      );
    }
    final mine = m.role == ChatRole.customer;
    final bg = mine ? theme.colorScheme.primary : theme.cardTheme.color ?? theme.colorScheme.surface;
    final fg = mine ? theme.colorScheme.onPrimary : theme.colorScheme.onSurface;
    const r = Radius.circular(20), small = Radius.circular(6);
    final text = plainText(m.text);
    return Align(
      alignment: mine ? Alignment.centerRight : Alignment.centerLeft,
      child: ConstrainedBox(
        constraints: BoxConstraints(maxWidth: MediaQuery.sizeOf(context).width * 0.82),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Column(
            crossAxisAlignment: mine ? CrossAxisAlignment.end : CrossAxisAlignment.start,
            children: [
              if (m.role == ChatRole.staff)
                Padding(
                  padding: const EdgeInsets.only(left: 6, bottom: 4),
                  child: Text(
                    l.chatStaffName(m.staffName.isEmpty ? 'Kilele Bank' : m.staffName),
                    key: const Key('support-staff-name'),
                    style: theme.textTheme.labelSmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                  ),
                ),
              DecoratedBox(
                decoration: BoxDecoration(
                  color: bg,
                  borderRadius: BorderRadius.only(
                    topLeft: r,
                    topRight: r,
                    bottomLeft: mine ? r : small,
                    bottomRight: mine ? small : r,
                  ),
                ),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (text.isNotEmpty)
                        Text(text, style: theme.textTheme.bodyMedium?.copyWith(color: fg, height: 1.4)),
                      if (typing && text.isEmpty)
                        Row(
                          key: const Key('support-typing'),
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            SizedBox.square(
                              dimension: 12,
                              child: CircularProgressIndicator(
                                strokeWidth: 2,
                                color: theme.colorScheme.onSurfaceVariant,
                              ),
                            ),
                            const SizedBox(width: 10),
                            Flexible(
                              child: Text(
                                status,
                                style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                              ),
                            ),
                          ],
                        ),
                    ],
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _Chips extends StatelessWidget {
  const _Chips({required this.actions, required this.onTap});

  final List<ChatAction> actions;
  final void Function(ChatAction) onTap;

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return Padding(
      padding: const EdgeInsets.only(top: 4, bottom: 4),
      child: Wrap(
        spacing: 8,
        runSpacing: 8,
        children: [
          for (final a in actions)
            if (actionLabel(l, a.kind) case final label?)
              ActionChip(key: Key('support-action-${a.kind}'), label: Text(label), onPressed: () => onTap(a)),
        ],
      ),
    );
  }
}

/// A suggested action's button, or null for one this app doesn't know.
String? actionLabel(AppLocalizations l, String kind) => switch (kind) {
  'open_loan' => l.actionOpenLoan,
  'pay_loan' => l.actionPayLoan,
  'open_card' => l.actionOpenCard,
  'freeze_card' => l.actionFreezeCard,
  'open_statement' => l.actionOpenStatement,
  'set_limits' => l.actionSetLimits,
  'send_money' => l.actionSendMoney,
  'pay_bill' => l.actionPayBill,
  'withdraw' => l.actionWithdraw,
  'talk_to_person' => l.talkToPerson,
  _ => null,
};

/// Something the assistant looked up, as the bank's own data shows it.
class _ChatCardView extends StatelessWidget {
  const _ChatCardView({required this.card, required this.onTap});

  final ChatCard card;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final Widget? body;
    try {
      body = _body(context);
    } on Object {
      return const SizedBox.shrink(); // data this app can't read: the text says it
    }
    if (body == null) return const SizedBox.shrink();
    return Padding(
      padding: const EdgeInsets.only(top: 4, bottom: 4, right: 32),
      child: SolidCard(key: Key('support-card-${card.kind}-${card.id}'), onTap: onTap, child: body),
    );
  }

  Widget? _body(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final day = DateFormat.MMMd(locale);
    final muted = theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant);
    final d = card.data;

    Widget head(String title, {String? sub, Widget? pill}) => Row(
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: theme.textTheme.titleSmall?.copyWith(fontWeight: FontWeight.w700)),
              if (sub != null && sub.isNotEmpty) Text(sub, style: muted),
            ],
          ),
        ),
        ?pill,
      ],
    );

    Widget figure(String label, String value) => Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: muted),
        Text(value, style: theme.textTheme.titleSmall?.copyWith(fontWeight: FontWeight.w700)),
      ],
    );

    switch (card.kind) {
      case 'loan':
        final loan = Loan.fromJson(d);
        final pill = switch (loan.status) {
          LoanStatus.closed => StatusPill(l.loanStatusClosed),
          _ when loan.inArrears => StatusPill(l.chatLoanOverdue, tone: PillTone.overdue),
          LoanStatus.active => StatusPill(l.chatLoanActive),
          _ => null,
        };
        final next = loan.nextDue;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            head('${loan.product.name} · ${loan.number}', pill: pill),
            const SizedBox(height: 12),
            Row(
              children: [
                Expanded(child: figure(l.chatPrincipal, formatMoney(loan.principal, loan.currency))),
                Expanded(child: figure(l.chatInstalment, formatMoney(loan.instalment, loan.currency))),
              ],
            ),
            if (next != null) ...[
              const SizedBox(height: 10),
              Text(l.chatNextDue(day.format(next.dueDate), formatMoney(next.payment, loan.currency)), style: muted),
            ],
          ],
        );
      case 'card':
        final c = BankCard.fromJson(d);
        return head(
          l.chatCardTitle(c.last4),
          sub: c.name,
          pill: c.frozen ? StatusPill(l.cardFrozen, tone: PillTone.peach) : null,
        );
      case 'payment':
        final p = Payment.fromJson(d);
        final status = paymentStatusText(l, p.status);
        return head(
          p.payee,
          sub: '${formatMoney(p.amount, p.currency)} · ${day.format(p.createdAt.toLocal())}',
          pill: status.isEmpty
              ? null
              : StatusPill(status, tone: p.status == PaymentStatus.failed ? PillTone.overdue : PillTone.sage),
        );
      case 'transaction':
        final e = Entry.fromJson(d);
        final sign = e.isCredit ? '+' : '−';
        return head(
          e.description,
          sub: day.format(e.at.toLocal()),
          pill: Text(
            '$sign${formatMoney(e.amount, e.currency)}',
            style: theme.textTheme.titleSmall?.copyWith(
              fontWeight: FontWeight.w700,
              color: e.isCredit ? context.bot.moneyIn : null,
            ),
          ),
        );
      case 'account':
        final number = d['account_number'] as String? ?? '';
        final name = (d['product'] as Map<String, dynamic>?)?['name'] as String? ?? number;
        final balance = (d['balance'] as num?)?.toInt();
        return head(
          name,
          sub: number,
          pill: balance == null ? null : figure(l.chatBalance, formatMoney(balance, d['currency'] as String? ?? 'TZS')),
        );
    }
    return null;
  }
}

class _Composer extends StatelessWidget {
  const _Composer({required this.controller, required this.busy, required this.hint, required this.onSend});

  final TextEditingController controller;
  final bool busy;
  final String hint;
  final VoidCallback onSend;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return SafeArea(
      top: false,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 4, 16, 12),
        child: DecoratedBox(
          decoration: ShapeDecoration(
            color: theme.cardTheme.color ?? theme.colorScheme.surface,
            shape: const StadiumBorder(),
          ),
          child: Padding(
            padding: const EdgeInsets.only(left: 18, right: 6, top: 4, bottom: 4),
            child: Row(
              children: [
                Expanded(
                  child: TextField(
                    key: const Key('support-input'),
                    controller: controller,
                    minLines: 1,
                    maxLines: 4,
                    maxLength: 1000,
                    textInputAction: TextInputAction.send,
                    onSubmitted: (_) => onSend(),
                    decoration: InputDecoration(
                      hintText: hint,
                      border: InputBorder.none,
                      enabledBorder: InputBorder.none,
                      focusedBorder: InputBorder.none,
                      filled: false,
                      counterText: '',
                      isDense: true,
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                IconButton.filled(
                  key: const Key('support-send'),
                  style: IconButton.styleFrom(
                    backgroundColor: theme.colorScheme.primary,
                    foregroundColor: theme.colorScheme.onPrimary,
                  ),
                  tooltip: context.l10n.chatSend,
                  onPressed: busy ? null : onSend,
                  icon: const Icon(Icons.arrow_upward),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
