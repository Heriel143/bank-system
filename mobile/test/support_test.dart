import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kilele_bank/api/api_exception.dart';
import 'package:kilele_bank/api/models.dart';
import 'package:kilele_bank/api/token_store.dart';
import 'package:kilele_bank/api/sse.dart';
import 'package:kilele_bank/screens/support_screen.dart';

import 'loans_test.dart' show aminaLoan;
import 'money_test.dart' show aminaBank;
import 'support/fake_api.dart';

/// The loan as core's JSON has it: what a chat card carries.
const loanJson = <String, dynamic>{
  'id': 'ln1',
  'number': 'LN0000001',
  'status': 'active',
  'principal': 100000000,
  'instalment': 9167999,
  'product': {'id': 'lp1', 'name': 'Salary Loan', 'currency': 'TZS'},
  'next_due': {'number': 2, 'due_date': '2027-01-04', 'payment': 9167999, 'status': 'due'},
};

void main() {
  setUp(() {
    final binding = TestWidgetsFlutterBinding.ensureInitialized();
    binding.platformDispatcher.views.first
      ..physicalSize = const Size(1000, 2400)
      ..devicePixelRatio = 1;
  });

  tearDown(() {
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
      ..resetPhysicalSize()
      ..resetDevicePixelRatio();
  });

  Future<void> tap(WidgetTester tester, String key) async {
    final f = find.byKey(Key(key));
    await tester.ensureVisible(f.first);
    await tester.pumpAndSettle();
    await tester.tap(f.first);
    await tester.pumpAndSettle();
  }

  Future<void> openSupport(WidgetTester tester, FakeBankApi api) async {
    await tester.pumpWidget(testApp(api));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-profile');
    await tap(tester, 'profile-support');
  }

  Future<void> say(WidgetTester tester, String text) async {
    await tester.enterText(find.byKey(const Key('support-input')), text);
    await tap(tester, 'support-send');
  }

  testWidgets('a streamed answer, with the loan as a card and a button that opens it', (tester) async {
    final api = aminaBank()..loanList.add(aminaLoan(current: true));
    final answer = ChatMessage(
      id: 'a1',
      role: ChatRole.assistant,
      text: 'That was the **first instalment** of your Salary Loan.',
      at: DateTime(2026, 12, 26),
      cards: const [ChatCard(kind: 'loan', id: 'ln1', data: loanJson)],
      actions: const [ChatAction(kind: 'open_loan', target: 'ln1')],
    );
    api.chatReplies.add([
      const ChatStatus('Looking at your loans…'),
      const ChatDelta('That was the **first instalment**'),
      const ChatDelta(' of your Salary Loan.'),
      const ChatCardEvent(ChatCard(kind: 'loan', id: 'ln1', data: loanJson)),
      const ChatActionEvent(ChatAction(kind: 'open_loan', target: 'ln1')),
      ChatDone(answer),
    ]);
    await openSupport(tester, api);
    expect(find.text('BOT Assistant'), findsOneWidget);
    expect(find.text('AI · can make mistakes'), findsOneWidget);
    expect(find.byKey(const Key('support-pin-banner')), findsOneWidget);
    expect(find.text("Hi Amina! I'm BOT. What do you need?"), findsOneWidget);
    expect(api.calls, contains('startChat en'));

    await tap(tester, 'support-starter-0');
    expect(api.chatSent, ['Why was money taken from my account?']);
    // Markdown dropped; the card is core's data.
    expect(find.text('That was the first instalment of your Salary Loan.'), findsOneWidget);
    expect(find.text('Salary Loan · LN0000001'), findsOneWidget);
    expect(find.text('TSh 1,000,000.00'), findsOneWidget);
    expect(find.textContaining('Next: Jan 4'), findsOneWidget);
    expect(find.byKey(const Key('support-starter-0')), findsNothing);

    await tap(tester, 'support-action-open_loan');
    expect(find.text('LN0000001'), findsWidgets); // the loan's own screen
  });

  testWidgets('a PIN gets a second look, and can be kept back', (tester) async {
    final api = aminaBank();
    await openSupport(tester, api);
    await say(tester, 'my PIN is 4821');
    expect(find.text('This looks like a PIN or card number'), findsOneWidget);
    await tap(tester, 'secret-edit');
    expect(api.chatSent, isEmpty);
    expect(find.text('my PIN is 4821'), findsOneWidget); // still in the box
    await tap(tester, 'support-send');
    await tap(tester, 'secret-send');
    expect(api.chatSent, ['my PIN is 4821']);
  });

  testWidgets('a person: the queue, their reply with their name, and back to BOT', (tester) async {
    final api = aminaBank();
    await openSupport(tester, api);
    await tap(tester, 'support-person');
    expect(api.calls, contains('askPerson'));
    expect(find.text('With a person · Kilele Bank'), findsOneWidget);
    expect(find.textContaining("You're in the queue"), findsOneWidget);

    await say(tester, 'It was on 20 Dec');
    expect(find.text('It was on 20 Dec'), findsOneWidget);
    expect(find.byKey(const Key('support-typing')), findsNothing); // no model to wait on

    api.staffReply('Hello Amina, that was a TIPS transfer you sent.');
    await tester.pump(const Duration(seconds: 21)); // the screen looks again
    await tester.pumpAndSettle();
    expect(find.text('Neema · Kilele Bank'), findsOneWidget);
    expect(find.text('Hello Amina, that was a TIPS transfer you sent.'), findsOneWidget);

    await tap(tester, 'support-back');
    expect(api.calls, contains('endPerson'));
    expect(find.text('AI · can make mistakes'), findsOneWidget);
  });

  testWidgets('the model resting: a person instead', (tester) async {
    final api = aminaBank()..modelReady = false;
    await openSupport(tester, api);
    expect(find.byKey(const Key('support-resting')), findsOneWidget);
    await tap(tester, 'support-resting-person');
    expect(api.calls, contains('askPerson'));
    expect(find.byKey(const Key('support-resting')), findsNothing);
  });

  testWidgets('the model failing mid-answer, and too many messages', (tester) async {
    final api = aminaBank();
    api.chatReplies.add([const ChatFailed('model_unavailable')]);
    await openSupport(tester, api);
    await say(tester, 'hello');
    expect(find.byKey(const Key('support-resting')), findsOneWidget);

    api.nextChatError = const ApiException(code: 'assistant_busy', message: 'too many', status: 429);
    await say(tester, 'and again');
    expect(find.text('Too many messages. Try again in a few minutes.'), findsOneWidget);
    expect(find.text('and again'), findsWidgets); // back in the box, to send later
  });

  testWidgets('in Kiswahili', (tester) async {
    final api = aminaBank();
    await tester.pumpWidget(testApp(api, store: MemoryStore({'locale': 'sw'})));
    await tester.pumpAndSettle();
    await tap(tester, 'tab-profile');
    await tap(tester, 'profile-support');
    expect(api.calls, contains('startChat sw'));
    expect(find.text('Msaidizi wa BOT'), findsOneWidget);
    expect(find.text('BOT haitawahi kukuomba PIN au nenosiri lako'), findsOneWidget);
  });

  test('looksSecret', () {
    for (final s in ['4821', ' 123456 ', 'my PIN is 4821', 'nenosiri: 1357', 'card 4111 1111 1111 1111']) {
      expect(looksSecret(s), isTrue, reason: s);
    }
    for (final s in [
      'Why was TSh 183,360 taken on 4 Dec?',
      'account 0010000000025',
      'GePG control 991234567890',
      'my card PIN is blocked',
      'I paid 5000',
    ]) {
      expect(looksSecret(s), isFalse, reason: s);
    }
  });

  test('server-sent events, split anywhere', () async {
    const body =
        'event: start\ndata: {"message":{"id":"m1","role":"customer","text":"[PIN]"}}\n\n'
        'event: status\ndata: {"text":"Looking at your loans…"}\n\n'
        'event: delta\ndata: {"text":"Hi"}\n\n'
        ': a comment\n\n'
        'event: card\ndata: {"kind":"loan","id":"ln1","data":{"number":"LN1"}}\n\n'
        'event: done\ndata: {"message":{"id":"m2","role":"assistant","text":"Hi"},"to_person":false}\n\n';
    final bytes = utf8.encode(body);
    final chunks = [
      for (var i = 0; i < bytes.length; i += 7) bytes.sublist(i, i + 7 > bytes.length ? bytes.length : i + 7),
    ];
    final events = await chatEvents(Stream.fromIterable(chunks)).toList();
    expect(events.map((e) => e.runtimeType.toString()), [
      'ChatStarted',
      'ChatStatus',
      'ChatDelta',
      'ChatCardEvent',
      'ChatDone',
    ]);
    expect((events[0] as ChatStarted).message.text, '[PIN]');
    expect((events[1] as ChatStatus).text, 'Looking at your loans…');
    expect((events[3] as ChatCardEvent).card.data['number'], 'LN1');
  });
}
