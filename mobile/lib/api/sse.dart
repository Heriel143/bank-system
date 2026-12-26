import 'dart:convert';

import 'models.dart';

/// Reads server-sent events (event: name, data: JSON, then a blank line)
/// from a response body, as chat events. Unknown events are skipped.
Stream<ChatEvent> chatEvents(Stream<List<int>> body) async* {
  String? name;
  final data = StringBuffer();
  await for (final line in body.cast<List<int>>().transform(utf8.decoder).transform(const LineSplitter())) {
    if (line.isEmpty) {
      if (name != null) {
        final e = chatEvent(name, data.toString());
        if (e != null) yield e;
      }
      name = null;
      data.clear();
    } else if (line.startsWith('event:')) {
      name = line.substring(6).trim();
    } else if (line.startsWith('data:')) {
      if (data.isNotEmpty) data.write('\n');
      data.write(line.substring(5).trimLeft());
    }
  }
}

/// One event, from its name and JSON.
ChatEvent? chatEvent(String name, String json) {
  final Map<String, dynamic> d;
  try {
    d = jsonDecode(json.isEmpty ? '{}' : json) as Map<String, dynamic>;
  } on FormatException {
    return null;
  }
  String text() => d['text'] as String? ?? '';
  ChatMessage message() => ChatMessage.fromJson(d['message'] as Map<String, dynamic>? ?? const {});
  return switch (name) {
    'start' => ChatStarted(message()),
    'status' => ChatStatus(text()),
    'delta' => ChatDelta(text()),
    'replace' => ChatReplace(text()),
    'card' => ChatCardEvent(ChatCard.fromJson(d)),
    'action' => ChatActionEvent(ChatAction.fromJson(d)),
    'done' => ChatDone(message(), toPerson: d['to_person'] == true),
    'error' => ChatFailed(d['code'] as String? ?? 'unexpected'),
    _ => null,
  };
}
