import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../api/api_exception.dart';
import '../api/models.dart';
import '../state/providers.dart';
import '../util/validation.dart';
import '../widgets/common.dart';
import 'auth_screens.dart';

/// The customer's details: a new profile, or changes to one that hasn't been
/// approved yet.
class ProfileScreen extends ConsumerWidget {
  const ProfileScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final customer = ref.watch(customerProvider);
    final branches = ref.watch(branchesProvider);
    return Scaffold(
      appBar: AppBar(title: Text(l.profileTitle), actions: const [LanguageMenu(), SignOutButton()]),
      body: AsyncView<(Customer?, List<Branch>)>(
        value: switch ((customer, branches)) {
          (AsyncData(value: final c), AsyncData(value: final b)) => AsyncData((c, b)),
          (AsyncError(:final error, :final stackTrace), _) ||
          (_, AsyncError(:final error, :final stackTrace)) => AsyncError(error, stackTrace),
          _ => const AsyncLoading(),
        },
        onRetry: () {
          ref.invalidate(customerProvider);
          ref.invalidate(branchesProvider);
        },
        data: (v) => ProfileForm(customer: v.$1, branches: v.$2),
      ),
    );
  }
}

class SignOutButton extends ConsumerWidget {
  const SignOutButton({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    return IconButton(
      icon: const Icon(Icons.logout),
      tooltip: context.l10n.signOut,
      onPressed: () => signOut(context, ref),
    );
  }
}

/// Signs out, on the server and here, after asking.
Future<void> signOut(BuildContext context, WidgetRef ref) async {
  final l = context.l10n;
  final ok = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      content: Text(l.signOutConfirm),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context, false), child: Text(l.cancel)),
        FilledButton(
          key: const Key('confirm-sign-out'),
          onPressed: () => Navigator.pop(context, true),
          child: Text(l.signOut),
        ),
      ],
    ),
  );
  if (ok != true) return;
  await ref.read(apiProvider).logout();
  ref.read(sessionProvider).signedOut();
}

/// The server's objections, by field. A phone or NIDA number another
/// customer already has comes back as a plain 409 conflict, without fields
/// (backend/internal/core/customers.go, ErrPhoneTaken and ErrNIDATaken), so
/// its message says which field it is about.
Map<String, String> fieldErrors(ApiException e) {
  if (e.fields.isNotEmpty || e.code != 'conflict') return e.fields;
  final message = e.message.replaceFirst(RegExp(r'^conflict: '), '');
  if (message.contains('phone')) return {'phone': message};
  if (message.contains('NIDA')) return {'nida_number': message};
  return const {};
}

class ProfileForm extends ConsumerStatefulWidget {
  const ProfileForm({super.key, required this.customer, required this.branches});

  final Customer? customer;
  final List<Branch> branches;

  @override
  ConsumerState<ProfileForm> createState() => _ProfileFormState();
}

class _ProfileFormState extends ConsumerState<ProfileForm> {
  final _form = GlobalKey<FormState>();
  late final Map<String, TextEditingController> _text;
  String? _gender;
  String? _branchId;
  bool _busy = false;

  /// After the first try, fields check themselves as the customer types.
  bool _submitted = false;
  String? _error;
  Map<String, String> _serverErrors = const {};

  static const _fields = [
    'first_name',
    'middle_name',
    'last_name',
    'date_of_birth',
    'phone',
    'nationality',
    'nida_number',
    'region',
    'district',
    'street',
    'occupation',
  ];

  @override
  void initState() {
    super.initState();
    final d = widget.customer?.details;
    final initial = d?.toJson() ?? const {'nationality': 'TZ'};
    _text = {for (final f in _fields) f: TextEditingController(text: '${initial[f] ?? ''}')};
    if (d != null) {
      // Shown as people write it, not as it's stored.
      if (d.phone.startsWith('+255')) _text['phone']!.text = '0${d.phone.substring(4)}';
      _gender = d.gender.isEmpty ? null : d.gender;
    }
    final ids = widget.branches.map((b) => b.id).toSet();
    _branchId = ids.contains(d?.homeBranchId) ? d!.homeBranchId : null;
  }

  @override
  void dispose() {
    for (final c in _text.values) {
      c.dispose();
    }
    super.dispose();
  }

  String _v(String field) => _text[field]!.text;

  Future<void> _save() async {
    setState(() {
      _submitted = true;
      _error = null;
      _serverErrors = const {};
    });
    final l = context.l10n;
    if (!_form.currentState!.validate()) {
      setState(() => _error = l.fixErrors);
      return;
    }
    final details = CustomerDetails(
      firstName: tidy(_v('first_name')),
      middleName: tidy(_v('middle_name')),
      lastName: tidy(_v('last_name')),
      dateOfBirth: _v('date_of_birth').trim(),
      gender: _gender!,
      phone: normalizePhone(_v('phone')),
      nationality: normalizeNationality(_v('nationality')),
      nidaNumber: normalizeNida(_v('nida_number')),
      region: tidy(_v('region')),
      district: tidy(_v('district')),
      street: tidy(_v('street')),
      occupation: tidy(_v('occupation')),
      homeBranchId: _branchId!,
    );
    final api = ref.read(apiProvider);
    setState(() => _busy = true);
    try {
      widget.customer == null ? await api.createProfile(details) : await api.updateProfile(details);
      ref.invalidate(customerProvider);
      if (mounted) context.go('/documents');
    } on ApiException catch (e) {
      setState(() {
        _serverErrors = fieldErrors(e);
        _error = _serverErrors.isNotEmpty ? l.fixErrors : errorText(l, e);
      });
      _form.currentState!.validate();
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _field(
    String name,
    String label,
    Issue? Function(String value) check, {
    String? hint,
    TextInputType? keyboard,
    List<String>? autofill,
    TextCapitalization caps = TextCapitalization.words,
  }) {
    final l = context.l10n;
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: TextFormField(
        key: Key(name),
        controller: _text[name],
        decoration: InputDecoration(labelText: label, helperText: hint, border: const OutlineInputBorder()),
        keyboardType: keyboard,
        textCapitalization: caps,
        autofillHints: autofill,
        textInputAction: TextInputAction.next,
        validator: validator(l, (v) => check(v ?? ''), serverError: () => _serverErrors[name]),
        onChanged: (_) {
          if (_serverErrors.containsKey(name)) setState(() => _serverErrors = {..._serverErrors}..remove(name));
        },
      ),
    );
  }

  Future<void> _pickDate() async {
    final now = DateTime.now();
    final current = DateTime.tryParse(_v('date_of_birth'));
    final picked = await showDatePicker(
      context: context,
      initialDate: current ?? DateTime(now.year - 25, now.month, now.day),
      firstDate: DateTime(1900),
      lastDate: now,
      initialEntryMode: DatePickerEntryMode.calendarOnly,
    );
    if (picked != null) {
      final y = picked.year.toString().padLeft(4, '0');
      final m = picked.month.toString().padLeft(2, '0');
      final d = picked.day.toString().padLeft(2, '0');
      setState(() => _text['date_of_birth']!.text = '$y-$m-$d');
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = context.l10n;
    return FormWidth(
      child: Form(
        key: _form,
        autovalidateMode: _submitted ? AutovalidateMode.onUserInteraction : AutovalidateMode.disabled,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 12, 20, 32),
          children: [
            Text(l.profileIntro, style: Theme.of(context).textTheme.bodyLarge),
            SectionTitle(l.sectionPersonal),
            _field(
              'first_name',
              l.firstName,
              (v) => validateText(v, required: true),
              autofill: [AutofillHints.givenName],
            ),
            _field(
              'middle_name',
              l.middleName,
              (v) => validateText(v, required: false),
              autofill: [AutofillHints.middleName],
            ),
            _field(
              'last_name',
              l.lastName,
              (v) => validateText(v, required: true),
              autofill: [AutofillHints.familyName],
            ),
            Padding(
              padding: const EdgeInsets.only(bottom: 14),
              child: TextFormField(
                key: const Key('date_of_birth'),
                controller: _text['date_of_birth'],
                decoration: InputDecoration(
                  labelText: l.dateOfBirth,
                  helperText: l.dateOfBirthHint,
                  border: const OutlineInputBorder(),
                  suffixIcon: IconButton(icon: const Icon(Icons.calendar_month), onPressed: _pickDate),
                ),
                keyboardType: TextInputType.datetime,
                validator: validator(
                  l,
                  (v) => validateDateOfBirth(v ?? ''),
                  serverError: () => _serverErrors['date_of_birth'],
                ),
              ),
            ),
            FormField<String>(
              key: const Key('gender'),
              initialValue: _gender,
              validator: validator(l, validateGender, serverError: () => _serverErrors['gender']),
              builder: (state) => InputDecorator(
                decoration: InputDecoration(
                  labelText: l.gender,
                  errorText: state.errorText,
                  border: InputBorder.none,
                  contentPadding: EdgeInsets.zero,
                ),
                child: Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: SegmentedButton<String>(
                    emptySelectionAllowed: true,
                    segments: [
                      ButtonSegment(value: 'female', label: Text(l.female)),
                      ButtonSegment(value: 'male', label: Text(l.male)),
                    ],
                    selected: {?_gender},
                    onSelectionChanged: (s) {
                      setState(() => _gender = s.isEmpty ? null : s.first);
                      state.didChange(_gender);
                    },
                  ),
                ),
              ),
            ),
            const SizedBox(height: 14),
            _field(
              'phone',
              l.phone,
              validatePhone,
              hint: l.phoneHint,
              keyboard: TextInputType.phone,
              autofill: [AutofillHints.telephoneNumber],
              caps: TextCapitalization.none,
            ),
            SectionTitle(l.sectionIdentity),
            _field(
              'nationality',
              l.nationality,
              validateNationality,
              hint: l.nationalityHint,
              caps: TextCapitalization.characters,
            ),
            _field(
              'nida_number',
              l.nidaNumber,
              (v) => validateNida(v, nationality: _v('nationality')),
              hint: l.nidaHint,
              keyboard: TextInputType.number,
              caps: TextCapitalization.none,
            ),
            SectionTitle(l.sectionAddress),
            _field('region', l.region, (v) => validateText(v, required: true)),
            _field('district', l.district, (v) => validateText(v, required: true)),
            _field(
              'street',
              l.street,
              (v) => validateText(v, required: true, max: 200),
              autofill: [AutofillHints.streetAddressLine1],
            ),
            _field(
              'occupation',
              l.occupation,
              (v) => validateText(v, required: false),
              autofill: [AutofillHints.jobTitle],
            ),
            SectionTitle(l.sectionBank),
            DropdownButtonFormField<String>(
              key: const Key('home_branch_id'),
              initialValue: _branchId,
              isExpanded: true,
              decoration: InputDecoration(
                labelText: l.homeBranch,
                helperText: l.homeBranchHint,
                border: const OutlineInputBorder(),
              ),
              items: [
                for (final b in widget.branches)
                  DropdownMenuItem(
                    value: b.id,
                    child: Text(b.region.isEmpty ? b.name : '${b.name} · ${b.region}', overflow: TextOverflow.ellipsis),
                  ),
              ],
              onChanged: (id) => setState(() => _branchId = id),
              validator: validator(l, validateBranch, serverError: () => _serverErrors['home_branch_id']),
            ),
            if (_error != null) ...[
              const SizedBox(height: 16),
              Text(
                _error!,
                key: const Key('form-error'),
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ],
            const SizedBox(height: 24),
            BusyButton(key: const Key('save-profile'), label: l.saveAndContinue, busy: _busy, onPressed: _save),
          ],
        ),
      ),
    );
  }
}
