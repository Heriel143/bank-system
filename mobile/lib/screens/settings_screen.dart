import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../state/providers.dart';
import '../widgets/common.dart';
import 'profile_screen.dart';

class SettingsScreen extends ConsumerWidget {
  const SettingsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = context.l10n;
    final locale = ref.watch(localeProvider).languageCode;
    final customer = ref.watch(customerProvider).value;
    return Scaffold(
      appBar: AppBar(title: Text(l.settings)),
      body: FormWidth(
        child: ListView(
          children: [
            if (customer != null)
              ListTile(
                leading: const Icon(Icons.person_outline),
                title: Text('${customer.details.firstName} ${customer.details.lastName}'),
                subtitle: Text(l.customerNumber(customer.customerNumber)),
              ),
            const Divider(),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
              child: Text(l.language, style: Theme.of(context).textTheme.titleSmall),
            ),
            RadioGroup<String>(
              groupValue: locale,
              onChanged: (code) => ref.read(localeProvider.notifier).set(Locale(code!)),
              child: Column(
                children: [
                  RadioListTile(key: const Key('lang-en'), value: 'en', title: Text(l.english)),
                  RadioListTile(key: const Key('lang-sw'), value: 'sw', title: Text(l.swahili)),
                ],
              ),
            ),
            const Divider(),
            ListTile(
              key: const Key('sign-out'),
              leading: Icon(Icons.logout, color: Theme.of(context).colorScheme.error),
              title: Text(l.signOut, style: TextStyle(color: Theme.of(context).colorScheme.error)),
              onTap: () => signOut(context, ref),
            ),
          ],
        ),
      ),
    );
  }
}
