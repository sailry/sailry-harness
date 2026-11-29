import 'package:flutter/material.dart';
import 'package:flutter_svg/flutter_svg.dart';

/// The Beam face used by Desktop for stored `avatar-<seed>` role icons.
/// Ported from Boring Avatars (MIT), see assets/visuals/licenses/boring-avatars-MIT.txt.
class LegacyRoleAvatar extends StatelessWidget {
  const LegacyRoleAvatar(this.seed, {super.key, required this.size});

  final String seed;
  final double size;

  // Desktop's dark/light identicon palette in its original order.
  static const _palette = [
    (0x22d3ee, 0x0891b2),
    (0x60a5fa, 0x2563eb),
    (0xf472b6, 0xdb2777),
    (0xfbbf24, 0xd97706),
    (0x2dd4bf, 0x0d9488),
    (0xa78bfa, 0x7c3aed),
    (0xfb923c, 0xea580c),
    (0x818cf8, 0x4f46e5),
  ];

  static String _hex(int rgb) =>
      '#${(rgb & 0xffffff).toRadixString(16).padLeft(6, '0')}';

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final dark = theme.brightness == Brightness.dark;
    var hash = 0;
    for (final unit in seed.codeUnits) {
      hash = (hash * 31 + unit).toSigned(32);
    }
    final n = hash.abs();
    int color(int index) {
      final pair = _palette[index % _palette.length];
      return dark ? pair.$1 : pair.$2;
    }

    bool evenDigit(int place) {
      var value = n;
      for (var i = 0; i < place; i++) {
        value ~/= 10;
      }
      return value.isEven;
    }

    int unit(int span, int place) =>
        place != 0 && evenDigit(place) ? -(n % span) : n % span;
    int shift(int value) => value < 5 ? value + 4 : value;

    final body = color(n);
    final bright =
        (body >> 16) * 299 + (body >> 8 & 255) * 587 + (body & 255) * 114 >=
        128000;
    final ink = _hex(
      (bright == dark ? theme.colorScheme.surface : theme.colorScheme.onSurface)
          .toARGB32(),
    );
    final x = shift(unit(10, 1));
    final y = shift(unit(10, 2));
    final faceX = x > 6 ? x / 2 : unit(8, 1);
    final faceY = y > 6 ? y / 2 : unit(7, 2);
    final mouthY = 19 + n % 3;
    final mouth = evenDigit(2)
        ? '<path d="M15 ${mouthY}c2 1 4 1 6 0" stroke="$ink" fill="none" stroke-linecap="round"/>'
        : '<path d="M13,$mouthY a1,0.75 0 0,0 10,0" fill="$ink"/>';
    final svg =
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="none">'
        '<rect width="36" height="36" fill="${_hex(color(n + 13))}"/>'
        '<rect width="36" height="36" rx="${evenDigit(1) ? 36 : 6}" fill="${_hex(body)}" '
        'transform="translate($x $y) rotate(${n % 360} 18 18) scale(${1 + (n % 3) / 10})"/>'
        '<g transform="translate($faceX $faceY) rotate(${unit(10, 3)} 18 18)">$mouth'
        '<rect x="${14 - n % 5}" y="14" width="1.5" height="2" rx="1" fill="$ink"/>'
        '<rect x="${20 + n % 5}" y="14" width="1.5" height="2" rx="1" fill="$ink"/></g></svg>';
    return ClipOval(
      child: SvgPicture.string(
        svg,
        width: size,
        height: size,
        excludeFromSemantics: true,
      ),
    );
  }
}
