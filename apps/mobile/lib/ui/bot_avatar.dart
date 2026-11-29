import 'dart:convert';

import 'package:flutter/widgets.dart';

import '../shell/assembly.dart';
import 'bot_portraits.g.dart';
import 'legacy_role_avatar.dart';

/// A stored portrait or the same deterministic gallery card used by Desktop.
class BotAvatar extends StatelessWidget {
  const BotAvatar(this.icon, {super.key, required this.size, this.identity});

  final String icon;
  final double size;
  final String? identity;

  static final _gallery = botPortraitIDs.toSet();
  static final _oldShape = RegExp(
    r'^bot-(droid|mech|alien|cat|ghost|cloud|circle|square|hexagon|triangle|star|flower|drop|pill|planet|spark)-(blue|violet|magenta|pink|red|coral|apricot|yellow|lime|green|teal|silver)$',
  );
  static final _oldSeed = RegExp(r'^avatar-([a-z0-9]{1,32})$');

  static bool supports(String icon, {Map<String, String> aliases = const {}}) =>
      _gallery.contains(icon) ||
      _gallery.contains(aliases[icon]) ||
      _oldShape.hasMatch(icon) ||
      _oldSeed.hasMatch(icon);

  static String forIdentity(String seed) {
    var hash = 0x811c9dc5;
    for (final byte in utf8.encode(seed)) {
      // FNV-1a over UTF-8. Split the prime for exact arithmetic on the web.
      final value = hash ^ byte;
      hash = ((value << 24) + value * 0x193) & 0xffffffff;
    }
    return botPortraitIDs[hash % seededPortraitCount];
  }

  @override
  Widget build(BuildContext context) {
    final seed = _oldSeed.firstMatch(icon);
    if (seed != null) return LegacyRoleAvatar(seed.group(1)!, size: size);

    final aliases = MobileAssemblyScope.maybeOf(context)?.legacyBotPortraits;
    final preset = _gallery.contains(icon) ? icon : aliases?[icon];
    final id = preset != null && _gallery.contains(preset)
        ? preset
        : forIdentity(_oldShape.hasMatch(icon) ? icon : identity ?? icon);
    return ClipOval(
      child: Image.asset(
        'assets/icons/$id.png',
        bundle: DefaultAssetBundle.of(context),
        scale: 1,
        width: size,
        height: size,
        fit: BoxFit.contain,
        excludeFromSemantics: true,
      ),
    );
  }
}
