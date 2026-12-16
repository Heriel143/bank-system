import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/widgets/bot/bot.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/state/providers.dart';

import 'support/fake_api.dart';

const aminaDetails = CustomerDetails(
  firstName: 'Amina',
  lastName: 'Juma',
  dateOfBirth: '1994-07-21',
  gender: 'female',
  phone: '+255754123456',
  nidaNumber: '19940721123450000127',
  region: 'Arusha',
  district: 'Arusha City',
  street: 'Sokoine Road',
  homeBranchId: 'b2',
);

final decided = DateTime.utc(2026, 12, 3, 10);

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    // Tall enough that the whole profile form is on screen.
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(1000, 3200)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> tapText(WidgetTester tester, String text) async {
    await tester.tap(find.text(text).last);
    await tester.pumpAndSettle();
  }

  Future<void> fill(WidgetTester tester, String key, String value) => tester.enterText(find.byKey(Key(key)), value);

  Future<void> typePin(WidgetTester tester, String pin) async {
    for (final d in pin.split('')) {
      await tester.tap(find.byKey(Key('pin-$d')));
    }
    await tester.pumpAndSettle();
  }

  /// Step 1, the email; step 2, a PIN, twice.
  Future<void> signUp(WidgetTester tester, FakeBankApi api, {bool start = true}) async {
    if (start) {
      await tester.pumpWidget(testApp(api));
      await tester.pumpAndSettle();
    }
    await tapText(tester, 'Create an account');
    await fill(tester, 'email', 'baraka@example.com');
    await tester.tap(find.byKey(const Key('submit')));
    await tester.pumpAndSettle();
    expect(find.text('Step 2 of 3'), findsOneWidget);
    await typePin(tester, '4826');
    await typePin(tester, '4826');
  }

  testWidgets('a new customer signs up, fills in the profile, adds documents and submits', (tester) async {
    final api = FakeBankApi();
    final picker = FakePicker();
    await tester.pumpWidget(testApp(api, picker: picker));
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('BOT'), findsOneWidget); // the wordmark

    // Sign up: an email and a PIN; signs in too, trusts this phone, and the
    // gate sends them to the profile form.
    await signUp(tester, api, start: false);
    expect(api.calls, ['signUp']);
    expect(api.device, isNotNull);
    expect(find.text('About you'), findsOneWidget);

    // Nothing filled in: every rule speaks up, and nothing is sent.
    await tester.tap(find.byKey(const Key('save-profile')));
    await tester.pumpAndSettle();
    expect(find.text('Required'), findsNWidgets(7)); // first, last, date, phone, region, district, street
    expect(find.text('Choose one'), findsOneWidget);
    expect(find.text('Required for Tanzanian citizens'), findsOneWidget);
    expect(find.text('Choose a branch'), findsOneWidget);
    expect(find.text('Please fix the highlighted fields.'), findsOneWidget);
    expect(api.calls, isNot(contains('createProfile')));

    // Filled in, with mistakes the app catches itself.
    await fill(tester, 'first_name', 'Baraka');
    await fill(tester, 'last_name', 'Mushi');
    await fill(tester, 'date_of_birth', '2015-01-01');
    await fill(tester, 'phone', '0222 123 456');
    await fill(tester, 'nida_number', '1234');
    await fill(tester, 'region', 'Kilimanjaro');
    await fill(tester, 'district', 'Moshi');
    await fill(tester, 'street', 'Mawenzi Road');
    await tapText(tester, 'Female');
    await tester.tap(find.byKey(const Key('home_branch_id')));
    await tester.pumpAndSettle();
    await tapText(tester, 'Arusha Branch · Arusha');
    await tester.tap(find.byKey(const Key('save-profile')));
    await tester.pumpAndSettle();
    expect(find.text('You must be at least 18 years old'), findsOneWidget);
    expect(find.text('Enter a Tanzanian mobile number, like 0754 123 456'), findsOneWidget);
    expect(find.text('Enter the 20 digits on your NIDA card'), findsOneWidget);
    expect(api.calls, isNot(contains('createProfile')));

    // Fixed; the server still has an objection, shown next to its field.
    await fill(tester, 'date_of_birth', '1990-04-26');
    await fill(tester, 'phone', '0754 123 456');
    await fill(tester, 'nida_number', '19900426-12345-00001-27');
    // As the server says it: a field error, with its reason.
    api.nextProfileError = const ApiException(
      code: 'invalid_input',
      message: 'invalid input: phone',
      status: 422,
      fields: {'phone': 'another customer has this phone number'},
      fieldCodes: {'phone': 'phone_taken'},
    );
    await tester.tap(find.byKey(const Key('save-profile')));
    await tester.pumpAndSettle();
    expect(find.text('Another customer has this phone number'), findsOneWidget);

    // Another number, and the profile is made, tidied as the server wants it.
    await fill(tester, 'phone', '0754 999 888');
    await tester.pumpAndSettle();
    expect(find.text('Another customer has this phone number'), findsNothing);
    await tester.tap(find.byKey(const Key('save-profile')));
    await tester.pumpAndSettle();
    final saved = api.customer!.details;
    expect(saved.phone, '+255754999888');
    expect(saved.nidaNumber, '19900426123450000127');
    expect(saved.nationality, 'TZ');
    expect(saved.gender, 'female');
    expect(saved.homeBranchId, 'b2');

    // Documents: submitting waits for an ID and a selfie.
    expect(find.text('Your documents'), findsOneWidget);
    final submit = find.byKey(const Key('submit-kyc'));
    expect(
      tester.widget<FilledButton>(find.descendant(of: submit, matching: find.byType(FilledButton))).onPressed,
      isNull,
    );

    await tapText(tester, 'Passport');
    await tester.tap(
      find.descendant(of: find.byKey(const Key('doc-identity')), matching: find.byKey(const Key('gallery'))),
    );
    await tester.pumpAndSettle();
    expect(find.text('Uploaded: Passport'), findsOneWidget);
    await tester.tap(
      find.descendant(of: find.byKey(const Key('doc-selfie')), matching: find.byKey(const Key('gallery'))),
    );
    await tester.pumpAndSettle();
    expect(api.calls, containsAllInOrder(['upload:passport', 'upload:selfie']));
    expect(picker.picks, 2);

    await tester.tap(submit);
    await tester.pumpAndSettle();
    expect(api.calls.last, 'submitKyc');
    expect(find.text("We're reviewing your application"), findsOneWidget);
    expect(find.text('Customer number KB00000042'), findsOneWidget);
  });

  testWidgets('a weak PIN, or two that differ, are caught before anything is sent', (tester) async {
    final api = FakeBankApi();
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tapText(tester, 'Create an account');
    await tester.tap(find.byKey(const Key('submit')));
    await tester.pumpAndSettle();
    expect(find.text('Step 2 of 3'), findsNothing); // no email, no step 2
    await fill(tester, 'email', 'baraka@example.com');
    await tester.tap(find.byKey(const Key('submit')));
    await tester.pumpAndSettle();

    await typePin(tester, '1234');
    expect(find.text('Too easy to guess. Avoid repeats and runs like 1234.'), findsOneWidget);
    await typePin(tester, '7777');
    expect(find.text('Too easy to guess. Avoid repeats and runs like 1234.'), findsOneWidget);
    await typePin(tester, '4826');
    expect(find.byKey(const Key('pin-again')), findsOneWidget);
    await typePin(tester, '4862');
    expect(find.text("The PINs don't match. Choose one again."), findsOneWidget);
    expect(find.byKey(const Key('pin-first')), findsOneWidget);
    expect(api.calls, isEmpty);
  });

  testWidgets('an email already registered says so', (tester) async {
    final api = FakeBankApi()..registered['baraka@example.com'] = '4826';
    await signUp(tester, api);
    expect(find.text('This email is already registered. Sign in instead.'), findsOneWidget);
    expect(api.device, isNull);
  });

  testWidgets('a rejected customer sees why, and can fix their details', (tester) async {
    final api = FakeBankApi()
      ..signedIn = true
      ..customer = Customer(
        id: 'c1',
        customerNumber: 'KB00000042',
        details: aminaDetails,
        status: CustomerStatus.rejected,
        latestReview: KycReview(
          decision: 'rejected',
          reason: "The NIDA number doesn't match the card.",
          decidedAt: decided,
        ),
      );
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    expect(find.text("We couldn't approve your application"), findsOneWidget);
    expect(find.text("The NIDA number doesn't match the card."), findsOneWidget);

    await tapText(tester, 'Edit your details');
    // The form starts from what they told us, the phone as people write it.
    expect(find.widgetWithText(TextFormField, '0754123456'), findsOneWidget);
    await tester.tap(find.byKey(const Key('save-profile')));
    await tester.pumpAndSettle();
    expect(api.calls, ['updateProfile']);
    expect(find.text('Your documents'), findsOneWidget);
  });

  testWidgets('the app speaks Kiswahili, and remembers it', (tester) async {
    final store = MemoryStore();
    await tester.pumpWidget(testApp(FakeBankApi(), store: store));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('lang-sw')));
    await tester.pumpAndSettle();
    expect(find.text('Fungua akaunti'), findsOneWidget);
    expect(find.text('Tayari natumia BOT'), findsOneWidget);
    expect(store.values[LocaleController.key], 'sw');
  });

  testWidgets('an active customer opens an account and signs out', (tester) async {
    final api = FakeBankApi()
      ..signedIn = true
      ..customer = const Customer(
        id: 'c1',
        customerNumber: 'KB00000042',
        details: aminaDetails,
        status: CustomerStatus.active,
      );
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    expect(find.text('Hello, Amina'), findsOneWidget);
    expect(find.text("You don't have an account yet."), findsOneWidget);

    await tester.tap(find.byKey(const Key('open-account')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Minimum balance TSh 10,000.00'), findsOneWidget);
    expect(find.textContaining('Interest 3.5% a year'), findsOneWidget);
    await tester.tap(find.byKey(const Key('product-SAV-TZS')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('open-this')));
    await tester.pumpAndSettle();
    expect(api.calls, ['openAccount']);
    expect(find.byKey(const Key('balance')), findsOneWidget);
    expect(
      tester
          .widget<BigAmount>(find.descendant(of: find.byKey(const Key('balance')), matching: find.byType(BigAmount)))
          .minor,
      0,
    );
    expect(find.textContaining('No transactions yet'), findsOneWidget);

    await tester.pageBack();
    await tester.pumpAndSettle();
    expect(find.text('0110000010'), findsOneWidget); // Home shows it now
    expect(find.byKey(const Key('home-send')), findsOneWidget);

    await tester.tap(find.byKey(const Key('tab-profile')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('sign-out')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('confirm-sign-out')));
    await tester.pumpAndSettle();
    expect(api.calls.last, 'logout');
    expect(find.text('Create an account'), findsOneWidget);
  });

  testWidgets('a customer asked for more sees what the officer wants', (tester) async {
    final api = FakeBankApi()
      ..signedIn = true
      ..customer = Customer(
        id: 'c1',
        customerNumber: 'KB00000042',
        details: aminaDetails,
        status: CustomerStatus.pendingKyc,
        latestReview: KycReview(decision: 'more_info', reason: 'The ID photo is blurred.', decidedAt: decided),
      );
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    expect(find.text('The bank needs more from you'), findsOneWidget);
    expect(find.text('From the officer'), findsOneWidget);
    expect(find.text('The ID photo is blurred.'), findsOneWidget);
    expect(find.byKey(const Key('kyc-documents')), findsOneWidget);
  });

  testWidgets("the server's objections are shown in Kiswahili too", (tester) async {
    final store = MemoryStore({LocaleController.key: 'sw'});
    final api = FakeBankApi()..signedIn = true;
    api.nextProfileError = const ApiException(
      code: 'invalid_input',
      message: 'invalid input: nida_number, phone',
      status: 422,
      fields: {
        'phone': 'another customer has this phone number',
        'nida_number': 'another customer has this NIDA number',
      },
      fieldCodes: {'phone': 'phone_taken', 'nida_number': 'nida_taken'},
    );
    await tester.pumpWidget(testApp(api, store: store));
    await tester.pumpAndSettle();
    expect(find.text('Kuhusu wewe'), findsOneWidget);
    await fill(tester, 'first_name', 'Amina');
    await fill(tester, 'last_name', 'Juma');
    await fill(tester, 'date_of_birth', '1994-07-21');
    await fill(tester, 'phone', '0754 123 456');
    await fill(tester, 'nida_number', '19940721-12345-00001-27');
    await fill(tester, 'region', 'Arusha');
    await fill(tester, 'district', 'Arusha City');
    await fill(tester, 'street', 'Sokoine Road');
    await tapText(tester, 'Mwanamke');
    await tester.tap(find.byKey(const Key('home_branch_id')));
    await tester.pumpAndSettle();
    await tapText(tester, 'Arusha Branch · Arusha');
    await tester.tap(find.byKey(const Key('save-profile')));
    await tester.pumpAndSettle();
    expect(find.text('Mteja mwingine ana namba hii ya simu'), findsOneWidget);
    expect(find.text('Mteja mwingine ana namba hii ya NIDA'), findsOneWidget);
    expect(find.text('another customer has this phone number'), findsNothing);
  });
}
