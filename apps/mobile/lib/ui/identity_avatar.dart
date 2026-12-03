import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../runtime/json.dart';
import 'bot_avatar.dart';
import 'icons.dart';
import 'legacy_role_avatar.dart';
import 'project_icon.dart';

/// Matches Desktop's filled team and role identities using the same color names.
class IdentityAvatar extends StatelessWidget {
  const IdentityAvatar({
    super.key,
    required this.fallback,
    this.identity,
    this.size = 32,
    this.selected = true,
  });

  final Map<String, dynamic>? identity;
  final String fallback;
  final double size;
  final bool selected;

  // GPUI Kit's named 500 color scale for filled identities in either theme.
  static const colors = {
    'blue': Color(0xff3b82f6),
    'indigo': Color(0xff6366f1),
    'violet': Color(0xff8b5cf6),
    'magenta': Color(0xffd946ef),
    'red': Color(0xffef4444),
    'orange': Color(0xfff97316),
    'amber': Color(0xfff59e0b),
    'green': Color(0xff22c55e),
    'teal': Color(0xff14b8a6),
    'cyan': Color(0xff06b6d4),
  };

  @override
  Widget build(BuildContext context) {
    final appearance = object(identity?['appearance']);
    final icon = text(appearance['icon']);
    final id = text(identity?['id']);
    if (fallback == 'bot' &&
        (icon.isNotEmpty || id.isNotEmpty) &&
        !ProjectIcon.assets.contains(icon)) {
      return Opacity(
        opacity: selected ? 1 : .6,
        child: BotAvatar(icon, size: size, identity: id),
      );
    }
    final color = appearance['color'];
    final named = appearance.isNotEmpty && color != 'none';
    final theme = Theme.of(context).colorScheme;
    final fill = named
        ? colors[color] ?? colors['blue']!
        : theme.surfaceContainerHigh;
    final foreground = named ? Colors.white : theme.onSurfaceVariant;
    return SizedBox.square(
      dimension: size,
      child: DecoratedBox(
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: selected ? fill : fill.withValues(alpha: .35),
        ),
        child: Center(
          child: Opacity(
            opacity: selected ? 1 : .6,
            child: ProjectIcon.assets.contains(appearance['icon'])
                ? ProjectIcon(
                    project: identity!,
                    size: size * .6,
                    color: foreground,
                  )
                : AppIcon(fallback, size: size * .6, color: foreground),
          ),
        ),
      ),
    );
  }
}

/// Matches Desktop's `kit.SquadAvatar`: up to three overlapping member
/// portraits inside a square of [size], separated by a subtle ring in the
/// surrounding surface color. One member renders that Bot's portrait directly;
/// zero members falls back to the deterministic Bauhaus mark for [id].
class SquadAvatar extends StatelessWidget {
  const SquadAvatar({
    super.key,
    required this.id,
    required this.members,
    this.size = 40,
    this.ringColor,
  });

  final String id;
  final List<Map<String, dynamic>> members;
  final double size;
  final Color? ringColor;

  @override
  Widget build(BuildContext context) {
    if (members.isEmpty) {
      return LegacyRoleAvatar(id.isEmpty ? 'squad' : id, size: size);
    }
    if (members.length == 1) {
      return IdentityAvatar(
        identity: members.first,
        fallback: 'bot',
        size: size,
      );
    }
    final shown = members.take(3).toList();
    final memberSize = size * .66;
    final offset = size - memberSize;
    final ring = math.max(1.0, memberSize / 16);
    final ringBg = ringColor ?? Theme.of(context).colorScheme.surface;
    final positions = shown.length > 2
        ? [Offset(offset / 2, 0), Offset(0, offset), Offset(offset, offset)]
        : [Offset.zero, Offset(offset, offset)];
    return SizedBox.square(
      dimension: size,
      child: Stack(
        clipBehavior: Clip.none,
        children: [
          for (var i = 0; i < shown.length; i++)
            Positioned(
              left: positions[i].dx,
              top: positions[i].dy,
              child: Container(
                width: memberSize,
                height: memberSize,
                padding: EdgeInsets.all(ring),
                decoration: BoxDecoration(
                  color: ringBg,
                  shape: BoxShape.circle,
                ),
                child: IdentityAvatar(
                  identity: shown[i],
                  fallback: 'bot',
                  size: memberSize - 2 * ring,
                ),
              ),
            ),
        ],
      ),
    );
  }
}
