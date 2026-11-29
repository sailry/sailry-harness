import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/ui/bot_avatar.dart';

void main() {
  test('saved identifiers and generated portraits match Desktop', () {
    expect(BotAvatar.supports('bot-cat-teal'), isTrue);
    expect(BotAvatar.supports('bot-cat-black'), isFalse);
    expect(BotAvatar.supports('avatar-fox'), isFalse);
    expect(BotAvatar.forIdentity('reviewer'), 'bot-star-violet');
  });

  testWidgets('portraits render with and without antennae', (tester) async {
    for (final icon in ['bot-droid-blue', 'bot-cat-teal']) {
      await tester.pumpWidget(
        Directionality(
          textDirection: TextDirection.ltr,
          child: BotAvatar(icon, size: 32),
        ),
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    }
  });
}
