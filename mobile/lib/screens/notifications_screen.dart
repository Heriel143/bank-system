import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../api/models.dart';
import '../state/providers.dart';
import '../theme.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';

/// The inbox behind the bell: newest first, by day, with a filter by kind.
/// Opening it marks everything read.
class NotificationsScreen extends ConsumerStatefulWidget {
  const NotificationsScreen({super.key, this.now});

  /// For tests: what "today" is.
  final DateTime? now;

  @override
  ConsumerState<NotificationsScreen> createState() => _NotificationsScreenState();
}

class _NotificationsScreenState extends ConsumerState<NotificationsScreen> {
  NoticeKind? _kind;
  final _notices = <Notice>[];
  String? _cursor;
  bool _loading = false, _done = false;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _load(first: true);
  }

  Future<void> _load({bool first = false}) async {
    if (_loading || (!first && _done)) return;
    final kind = _kind;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final api = ref.read(apiProvider);
      final page = await api.notices(kind: kind, cursor: first ? null : _cursor);
      if (!mounted || kind != _kind) return; // the filter changed meanwhile
      setState(() {
        if (first) _notices.clear();
        _notices.addAll(page.notices);
        _cursor = page.nextCursor;
        _done = page.nextCursor == null;
      });
      if (first && kind == null && page.notices.any((n) => n.unread)) {
        await api.markNoticesRead();
        ref.invalidate(unreadNoticesProvider);
      }
    } on Exception catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  void _filter(NoticeKind? kind) {
    if (kind == _kind) return;
    setState(() {
      _kind = kind;
      _done = false;
      _cursor = null;
      _notices.clear();
      _loading = false;
    });
    _load(first: true);
  }

  void _open(Notice n) {
    if (n.link == 'withdraw') {
      context.push('/withdraw'); // cash codes cancelled: make a new one there
      return;
    }
    final parts = n.link.split(':');
    if (parts.length != 2 || parts[1].isEmpty) return;
    switch (parts[0]) {
      case 'loan':
        context.push('/loans/${parts[1]}');
      case 'account':
        context.push('/accounts/${parts[1]}');
      case 'payment':
        context.push('/payments/${parts[1]}');
      case 'standing-order':
        context.push('/standing-orders/${parts[1]}');
      case 'request':
        context.push('/requests/${parts[1]}');
      case 'card':
        context.push('/cards?card=${parts[1]}');
      case 'support':
        context.push('/support');
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final language = Localizations.localeOf(context).languageCode;
    final locale = Localizations.localeOf(context).toLanguageTag();

    final now = widget.now ?? DateTime.now();
    final today = DateTime(now.year, now.month, now.day);
    String group(DateTime at) {
      final t = at.toLocal();
      final d = DateTime(t.year, t.month, t.day);
      if (d == today) return l.today;
      if (d == today.subtract(const Duration(days: 1))) return l.yesterday;
      if (d.year == today.year && d.month == today.month) return l.thisMonth;
      return l.earlier;
    }

    String when(DateTime at) {
      final t = at.toLocal();
      final d = DateTime(t.year, t.month, t.day);
      if (d == today || d == today.subtract(const Duration(days: 1))) return DateFormat.Hm(locale).format(t);
      return DateFormat.MMMd(locale).format(t);
    }

    final groups = <String, List<Notice>>{};
    for (final n in _notices) {
      (groups[group(n.at)] ??= []).add(n);
    }

    final filters = [
      (null, l.filterAll),
      (NoticeKind.money, l.filterMoney),
      (NoticeKind.loans, l.filterLoans),
      (NoticeKind.security, l.filterSecurity),
      (NoticeKind.support, l.filterSupport),
    ];

    return Scaffold(
      appBar: AppBar(title: Text(l.notifications)),
      body: NotificationListener<ScrollNotification>(
        onNotification: (s) {
          if (s.metrics.pixels > s.metrics.maxScrollExtent - 200) _load();
          return false;
        },
        child: RefreshIndicator(
          onRefresh: () => _load(first: true),
          child: FormWidth(
            child: ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
              children: [
                SizedBox(
                  height: 40,
                  child: ListView.separated(
                    key: const Key('notice-filters'),
                    scrollDirection: Axis.horizontal,
                    itemCount: filters.length,
                    separatorBuilder: (_, _) => const SizedBox(width: 8),
                    itemBuilder: (_, i) {
                      final (kind, label) = filters[i];
                      return ChoiceChip(
                        key: Key('filter-${kind?.wire ?? 'all'}'),
                        label: Text(label),
                        selected: kind == _kind,
                        onSelected: (_) => _filter(kind),
                      );
                    },
                  ),
                ),
                const SizedBox(height: 8),
                if (_error != null && _notices.isEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 48),
                    child: ErrorPanel(error: _error!, onRetry: () => _load(first: true)),
                  )
                else if (_notices.isEmpty && !_loading)
                  Padding(
                    padding: const EdgeInsets.only(top: 48),
                    child: EmptyState(icon: Icons.notifications_none, title: l.noNotices, body: l.noNoticesBody),
                  ),
                for (final MapEntry(key: label, value: notices) in groups.entries) ...[
                  Padding(
                    padding: const EdgeInsets.fromLTRB(4, 12, 4, 4),
                    child: Semantics(
                      header: true,
                      child: Text(
                        label,
                        style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                      ),
                    ),
                  ),
                  SolidCard(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                    child: Column(
                      children: [
                        for (final n in notices)
                          BotTile(
                            key: Key('notice-${n.id}'),
                            title: n.titleIn(language),
                            subtitle: n.bodyIn(language),
                            leading: _KindSquare(n.kind),
                            trailing: Column(
                              crossAxisAlignment: CrossAxisAlignment.end,
                              children: [
                                Text(when(n.at), style: theme.textTheme.bodySmall),
                                if (n.unread) ...[const SizedBox(height: 6), const _Dot()],
                              ],
                            ),
                            onTap: n.link.isEmpty ? null : () => _open(n),
                          ),
                      ],
                    ),
                  ),
                ],
                if (_loading)
                  const Padding(
                    padding: EdgeInsets.all(16),
                    child: Center(child: CircularProgressIndicator()),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// An icon square, coloured by kind: sage for money, lilac for loans, peach
/// for security.
class _KindSquare extends StatelessWidget {
  const _KindSquare(this.kind);

  final NoticeKind kind;

  @override
  Widget build(BuildContext context) {
    final bot = context.bot;
    final (colors, icon) = switch (kind) {
      NoticeKind.money => (bot.sage, Icons.swap_vert),
      NoticeKind.loans => (bot.lilac, Icons.event_note_outlined),
      NoticeKind.security => (bot.peach, Icons.shield_outlined),
      NoticeKind.support => (bot.lilac, Icons.support_agent),
    };
    return Container(
      width: 44,
      height: 44,
      decoration: BoxDecoration(color: colors.background, borderRadius: BorderRadius.circular(BotTokens.radiusSm)),
      child: Icon(icon, size: 20, color: colors.foreground),
    );
  }
}

class _Dot extends StatelessWidget {
  const _Dot({super.key});

  @override
  Widget build(BuildContext context) => Container(
    width: 8,
    height: 8,
    decoration: const BoxDecoration(color: BotTokens.ember, shape: BoxShape.circle),
  );
}

/// The bell on Home, with a dot while anything is unread.
class NotificationBell extends ConsumerWidget {
  const NotificationBell({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final unread = ref.watch(unreadNoticesProvider).value ?? 0;
    return IconButton(
      key: const Key('bell'),
      tooltip: context.l10n.bellUnread(unread),
      onPressed: () async {
        await context.push('/notifications');
        ref.invalidate(unreadNoticesProvider);
      },
      icon: Stack(
        clipBehavior: Clip.none,
        children: [
          const Icon(Icons.notifications_none),
          if (unread > 0) const Positioned(right: 1, top: 1, child: _Dot(key: Key('bell-dot'))),
        ],
      ),
    );
  }
}
