import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../widgets/common.dart';

/// The customer's saved recipients: tap one to pay them, remove one, or add
/// one by account number once the bank says whose it is.
class RecipientsScreen extends ConsumerWidget {
  const RecipientsScreen({super.key});

  Future<void> _remove(BuildContext context, WidgetRef ref, Beneficiary b) async {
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
      if (context.mounted) showError(context, e);
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final theme = Theme.of(context);
    final list = ref.watch(beneficiariesProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.recipientsTitle)),
      floatingActionButton: FloatingActionButton.extended(
        key: const Key('add-recipient'),
        onPressed: () => context.push('/recipients/add'),
        icon: const Icon(Icons.person_add_alt),
        label: Text(l.addRecipient),
      ),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(beneficiariesProvider.future),
        child: AsyncView(
          value: list,
          onRetry: () => ref.invalidate(beneficiariesProvider),
          data: (items) => FormWidth(
            child: ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.only(top: 8, bottom: 96),
              children: [
                if (items.isEmpty)
                  Padding(
                    padding: const EdgeInsets.all(32),
                    child: Text(l.noRecipients, textAlign: TextAlign.center),
                  ),
                for (final b in items)
                  ListTile(
                    key: Key('beneficiary-${b.id}'),
                    leading: CircleAvatar(child: Text(b.nickname.characters.first.toUpperCase())),
                    title: Text(b.nickname),
                    subtitle: Text(
                      ['${b.name} · ${b.accountNumber}', if (!b.available) l.recipientCantReceive].join('\n'),
                    ),
                    isThreeLine: !b.available,
                    enabled: b.available,
                    onTap: () => context.push('/send?to=${b.accountNumber}'),
                    trailing: IconButton(
                      key: Key('remove-${b.id}'),
                      icon: Icon(Icons.delete_outline, color: theme.colorScheme.error),
                      tooltip: l.removeRecipient,
                      onPressed: () => _remove(context, ref, b),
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
