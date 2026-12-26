import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../widgets/bot/bot.dart';
import '../widgets/common.dart';

/// The customer's saved recipients: find one and tap to pay them, remove
/// one, or add someone new by account number once the bank says whose it is.
class RecipientsScreen extends ConsumerStatefulWidget {
  const RecipientsScreen({super.key});

  @override
  ConsumerState<RecipientsScreen> createState() => _RecipientsScreenState();
}

class _RecipientsScreenState extends ConsumerState<RecipientsScreen> {
  final _search = TextEditingController();

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _remove(Beneficiary b) async {
    final l = context.l10n;
    final messenger = ScaffoldMessenger.of(context);
    final yes = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l.removeRecipientConfirm(b.nickname)),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.cancel)),
          FilledButton(
            key: const Key('confirm-remove'),
            onPressed: () => Navigator.pop(context, true),
            child: Text(l.removeRecipient),
          ),
        ],
      ),
    );
    if (yes != true) return;
    try {
      await ref.read(apiProvider).deleteBeneficiary(b.id);
      ref.invalidate(beneficiariesProvider);
      messenger.showSnackBar(SnackBar(content: Text(l.recipientRemoved(b.nickname))));
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    }
  }

  bool _matches(Beneficiary b, String q) {
    if (q.isEmpty) return true;
    final digits = q.replaceAll(' ', '');
    return b.nickname.toLowerCase().contains(q) ||
        b.name.toLowerCase().contains(q) ||
        (digits.isNotEmpty && b.accountNumber.contains(digits));
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final list = ref.watch(beneficiariesProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.recipientsTitle)),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(beneficiariesProvider.future),
        child: AsyncView(
          value: list,
          onRetry: () => ref.invalidate(beneficiariesProvider),
          data: (items) {
            final q = _search.text.trim().toLowerCase();
            final shown = items.where((b) => _matches(b, q)).toList();
            return FormWidth(
              child: ListView(
                physics: const AlwaysScrollableScrollPhysics(),
                padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
                children: [
                  if (items.isNotEmpty) ...[
                    TextField(
                      key: const Key('search-recipients'),
                      controller: _search,
                      onChanged: (_) => setState(() {}),
                      decoration: InputDecoration(hintText: l.searchRecipients, prefixIcon: const Icon(Icons.search)),
                    ),
                    const SizedBox(height: 12),
                  ],
                  SolidCard(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                    child: BotTile(
                      key: const Key('add-recipient'),
                      icon: Icons.person_add_alt,
                      title: l.someoneNew,
                      subtitle: l.someoneNewBody,
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => context.push('/recipients/add'),
                    ),
                  ),
                  const SizedBox(height: 12),
                  if (items.isEmpty)
                    EmptyState(icon: Icons.people_outline, title: l.recipientsTitle, body: l.noRecipients)
                  else if (shown.isEmpty)
                    EmptyState(
                      key: const Key('no-matches'),
                      icon: Icons.search_off,
                      title: l.noMatches,
                      body: l.noMatchesBody,
                    )
                  else
                    SolidCard(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                      child: Column(
                        children: [
                          for (final b in shown)
                            Opacity(
                              opacity: b.available ? 1 : 0.55,
                              child: BotTile(
                                key: Key('beneficiary-${b.id}'),
                                leading: Initials(b.nickname),
                                title: b.nickname,
                                subtitle: [
                                  '${b.name} · ${b.accountNumber}',
                                  if (!b.available) l.recipientCantReceive,
                                ].join('\n'),
                                onTap: b.available ? () => context.push('/send?to=${b.accountNumber}') : null,
                                trailing: IconButton(
                                  key: Key('remove-${b.id}'),
                                  icon: Icon(Icons.delete_outline, color: theme.colorScheme.error),
                                  tooltip: l.removeRecipient,
                                  onPressed: () => _remove(b),
                                ),
                              ),
                            ),
                        ],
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

/// Adds a saved recipient: the number first, then, once the bank says whose
/// it is, a nickname.
class AddRecipientScreen extends ConsumerStatefulWidget {
  const AddRecipientScreen({super.key});

  @override
  ConsumerState<AddRecipientScreen> createState() => _AddRecipientScreenState();
}

class _AddRecipientScreenState extends ConsumerState<AddRecipientScreen> {
  final _form = GlobalKey<FormState>();
  final _number = TextEditingController();
  final _nickname = TextEditingController();
  Recipient? _found;
  Map<String, String> _fieldErrors = {};
  bool _busy = false;

  String get _digits => _number.text.replaceAll(RegExp(r'\s'), '');

  @override
  void dispose() {
    _number.dispose();
    _nickname.dispose();
    super.dispose();
  }

  Future<void> _lookUp() async {
    setState(() => _fieldErrors = {});
    if (!_form.currentState!.validate()) return;
    final l = context.l10n;
    setState(() => _busy = true);
    try {
      final r = await ref.read(apiProvider).lookup(_digits);
      if (!mounted) return;
      setState(() {
        _found = r;
        if (_nickname.text.trim().isEmpty) _nickname.text = r.name;
      });
    } on ApiException catch (e) {
      if (!mounted) return;
      final message = e.fields['number'] ?? e.fields['to_account_number'];
      if (message != null) {
        final code = e.fieldCodes['number'] ?? e.fieldCodes['to_account_number'];
        setState(() => _fieldErrors = {'number': serverFieldText(l, 'to_account_number', code, message)});
        _form.currentState!.validate();
      } else {
        showError(context, e);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _save() async {
    setState(() => _fieldErrors = {});
    if (!_form.currentState!.validate()) return;
    final l = context.l10n;
    final messenger = ScaffoldMessenger.of(context);
    setState(() => _busy = true);
    try {
      final b = await ref.read(apiProvider).addBeneficiary(_found!.accountNumber, _nickname.text.trim());
      ref.invalidate(beneficiariesProvider);
      messenger.showSnackBar(SnackBar(content: Text(l.recipientSaved(b.nickname))));
      if (mounted) context.pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.code == 'conflict') {
        setState(() => _fieldErrors = {'number': l.recipientExists});
        _form.currentState!.validate();
      } else if (e.fields.isNotEmpty) {
        setState(() {
          _fieldErrors = {
            for (final MapEntry(:key, :value) in e.fields.entries)
              (key == 'account_number' ? 'number' : key): serverFieldText(l, key, e.fieldCodes[key], value),
          };
        });
        _form.currentState!.validate();
      } else {
        showError(context, e);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final found = _found;
    return Scaffold(
      appBar: AppBar(title: Text(l.addRecipient)),
      body: Form(
        key: _form,
        child: FormWidth(
          child: ListView(
            padding: const EdgeInsets.all(16),
            children: [
              TextFormField(
                key: const Key('recipient-number'),
                controller: _number,
                decoration: InputDecoration(labelText: l.recipientNumber, hintText: l.recipientNumberHint),
                keyboardType: TextInputType.number,
                textInputAction: TextInputAction.search,
                onFieldSubmitted: (_) => _found == null ? _lookUp() : null,
                inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[\d ]'))],
                onChanged: (_) => setState(() {
                  _found = null;
                  _fieldErrors = {};
                }),
                validator: (v) {
                  if (!RegExp(r'^\d{13}$').hasMatch(_digits)) {
                    return (v ?? '').trim().isEmpty ? l.issueRequired : l.issueAccountNumber;
                  }
                  return _fieldErrors['number'];
                },
              ),
              const SizedBox(height: 16),
              if (found == null)
                BusyButton(key: const Key('look-up'), label: l.lookUp, busy: _busy, onPressed: _lookUp)
              else ...[
                Card(
                  color: theme.colorScheme.primaryContainer,
                  child: ListTile(
                    leading: const Icon(Icons.verified_user_outlined),
                    title: Text(found.name, key: const Key('found-name')),
                    subtitle: Text(found.own ? l.recipientOwn : l.recipientFound(found.name)),
                  ),
                ),
                const SizedBox(height: 16),
                TextFormField(
                  key: const Key('nickname'),
                  controller: _nickname,
                  maxLength: 50,
                  decoration: InputDecoration(labelText: l.nickname, hintText: l.nicknameHint),
                  validator: (v) => (v ?? '').trim().isEmpty ? l.issueRequired : _fieldErrors['nickname'],
                ),
                const SizedBox(height: 8),
                BusyButton(key: const Key('save-recipient'), label: l.saveRecipient, busy: _busy, onPressed: _save),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
