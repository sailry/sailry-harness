import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/children.dart';
import 'package:sailry_mobile/features/conversations/live/team.dart';
import 'package:sailry_mobile/features/conversations/live/team_controls.dart';
import 'package:sailry_mobile/runtime/session.dart';
import 'package:sailry_mobile/ui/bot_avatar.dart';
import 'package:sailry_mobile/ui/bot_portraits.g.dart';
import 'package:sailry_mobile/ui/identity_avatar.dart';
import 'package:sailry_mobile/ui/legacy_role_avatar.dart';
import 'package:sailry_mobile/ui/project_icon.dart';

String asset(WidgetTester tester, Finder within) {
  final image = tester.widget<Image>(
    find.descendant(of: within, matching: find.byType(Image)),
  );
  return (image.image as ExactAssetImage).assetName;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('stored IDs and UTF-8 identity seeds match Desktop', () {
    expect(botPortraitIDs.toSet(), hasLength(33));
    expect(botPortraitIDs.every((id) => BotAvatar.supports(id)), isTrue);
    expect(BotAvatar.supports('bot-cat-teal'), isTrue);
    expect(BotAvatar.supports('avatar-fox'), isTrue);
    expect(BotAvatar.supports('bot-cat-black'), isFalse);
    expect(BotAvatar.supports('avatar-fox/'), isFalse);
    expect(BotAvatar.supports('ow-missing'), isFalse);
    expect(BotAvatar.forIdentity('reviewer'), 'ow-monkey-capuchin');
    expect(BotAvatar.forIdentity('探索者'), 'ow-bear-polar');
    expect(BotAvatar.forIdentity(''), 'ow-owl-barn');
  });

  test('every bundled gallery card decodes at 512 pixels', () async {
    for (final id in botPortraitIDs) {
      final bytes = await rootBundle.load('assets/icons/$id.png');
      final codec = await ui.instantiateImageCodec(
        bytes.buffer.asUint8List(bytes.offsetInBytes, bytes.lengthInBytes),
      );
      try {
        expect(codec.frameCount, 1, reason: id);
        final frame = await codec.getNextFrame();
        try {
          expect(
            (frame.image.width, frame.image.height),
            (512, 512),
            reason: id,
          );
          final rgba = (await frame.image.toByteData(
            format: ui.ImageByteFormat.rawRgba,
          ))!;
          expect(rgba.getUint8(3), 0, reason: '$id rounded corner');
          expect(rgba.getUint8((48 * 512 + 48) * 4 + 3), 255, reason: id);
          expect(rgba.getUint8((256 * 512 + 256) * 4 + 3), 255, reason: id);
        } finally {
          frame.image.dispose();
        }
      } finally {
        codec.dispose();
      }
    }
  });

  testWidgets('the painted portrait has a circular silhouette', (tester) async {
    const boundary = Key('portrait-boundary');
    const icon = 'ow-fox-orange';
    const placeholder = Key('precache-context');
    await tester.pumpWidget(
      const MaterialApp(home: SizedBox(key: placeholder)),
    );
    final context = tester.element(find.byKey(placeholder));
    await tester.runAsync(
      () => precacheImage(
        ExactAssetImage(
          'assets/icons/$icon.png',
          bundle: DefaultAssetBundle.of(context),
        ),
        context,
      ),
    );
    await tester.pumpWidget(
      const MaterialApp(
        home: Center(
          child: RepaintBoundary(
            key: boundary,
            child: BotAvatar(icon, size: 64),
          ),
        ),
      ),
    );
    await tester.pump();
    final surface = tester.renderObject<RenderRepaintBoundary>(
      find.byKey(boundary),
    );
    final rgba = (await tester.runAsync(() async {
      final frame = await surface.toImage(pixelRatio: 1);
      try {
        expect((frame.width, frame.height), (64, 64));
        return await frame.toByteData(format: ui.ImageByteFormat.rawRgba);
      } finally {
        frame.dispose();
      }
    }))!;
    int alpha(int x, int y) => rgba.getUint8((y * 64 + x) * 4 + 3);
    // (6, 6) is opaque in the original rounded gallery card.
    expect(alpha(6, 6), 0);
    expect(alpha(57, 57), 0);
    expect(alpha(2, 32), 255);
    expect(alpha(32, 2), 255);
    expect(alpha(32, 32), 255);
  });

  testWidgets('stored, remapped and default identities draw the correct card', (
    tester,
  ) async {
    for (final (icon, expected) in [
      ('ow-bear-red-panda', 'ow-bear-red-panda'),
      ('bot-droid-blue', 'ow-chinchilla-gray'),
      ('bot-cat-teal', 'ow-fox-orange'),
      ('', 'ow-monkey-capuchin'),
      ('ow-unavailable', 'ow-monkey-capuchin'),
    ]) {
      await tester.pumpWidget(
        MaterialApp(
          home: Center(
            child: IdentityAvatar(
              fallback: 'bot',
              identity: {
                'id': 'reviewer',
                'appearance': {'icon': icon},
              },
            ),
          ),
        ),
      );
      final widget = find.byType(IdentityAvatar);
      expect(asset(tester, widget), 'assets/icons/$expected.png');
      expect(
        find.descendant(of: widget, matching: find.byType(ClipOval)),
        findsOneWidget,
      );
    }
    for (final (icon, renderer) in [
      ('avatar-fox', LegacyRoleAvatar),
      ('code', ProjectIcon),
    ]) {
      await tester.pumpWidget(
        MaterialApp(
          home: Center(
            child: IdentityAvatar(
              fallback: 'bot',
              identity: {
                'id': 'reviewer',
                'appearance': {'icon': icon},
              },
            ),
          ),
        ),
      );
      expect(find.byType(renderer), findsOneWidget, reason: icon);
      expect(find.byType(Image), findsNothing);
    }
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'team members and delegated activity resolve the same saved role',
    (tester) async {
      const role = {
        'id': 'reviewer',
        'name': 'Reviewer',
        'appearance': {'icon': 'ow-fox-orange'},
      };
      final host = HostConnection.test(
        id: 'node',
        label: 'Host',
        snapshot: {
          'roles': [role],
        },
        command: (_, _) async => {},
      );
      addTearDown(host.dispose);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              children: [
                TeamBar(
                  state: const SessionTeam(
                    {
                      'roles': {
                        'profiles': [
                          {'id': 'reviewer', 'name': 'Reviewer'},
                        ],
                      },
                    },
                    [],
                    catalog: [role],
                  ),
                  member: 'reviewer',
                  onTeam: () {},
                  onMember: (_) {},
                ),
                SizedBox(
                  key: const Key('child'),
                  child: childPortrait(host, {
                    'origin': {'role': 'reviewer'},
                  }, running: true),
                ),
              ],
            ),
          ),
        ),
      );
      final member = find.byKey(const ValueKey('team-member-reviewer'));
      expect(asset(tester, member), 'assets/icons/ow-fox-orange.png');
      expect(
        asset(tester, find.byKey(const Key('child'))),
        'assets/icons/ow-fox-orange.png',
      );
      expect(tester.widget<InkWell>(member).customBorder, isA<CircleBorder>());
      expect(tester.takeException(), isNull);
    },
  );
}
