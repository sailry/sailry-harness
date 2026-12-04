import 'package:flutter/material.dart';

import 'theme.dart';

class Surface extends StatelessWidget {
  const Surface({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
    this.radius = 20,
    this.onTap,
    this.kind = SurfaceKind.card,
  });
  final Widget child;
  final EdgeInsetsGeometry padding;
  final double radius;
  final VoidCallback? onTap;
  final SurfaceKind kind;
  @override
  Widget build(BuildContext context) {
    final borderRadius = BorderRadius.circular(radius);
    final fill = SailryTheme.glassFill(context, kind);
    final edge = SailryTheme.glassEdge(context, kind);
    final content = Material(
      type: MaterialType.transparency,
      child: Ink(
        decoration: BoxDecoration(gradient: fill),
        child: onTap != null
            ? InkWell(
                onTap: onTap,
                child: Padding(padding: padding, child: child),
              )
            : Padding(padding: padding, child: child),
      ),
    );
    Widget body = CustomPaint(
      foregroundPainter: _GlassBorderPainter(radius: radius, gradient: edge),
      child: content,
    );
    // Only true floating overlays (navigation bar, sheets) sit over scrolling
    // content and benefit from backdrop blur; cards sit over opaque AppBackground.
    if (kind != SurfaceKind.card) {
      body = BackdropFilter(
        filter: SailryTheme.glassFilter(context, kind),
        child: body,
      );
    }
    final surface = DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: borderRadius,
        boxShadow: SailryTheme.glassShadow(context, kind),
      ),
      child: ClipRRect(borderRadius: borderRadius, child: body),
    );
    return kind != SurfaceKind.card ? RepaintBoundary(child: surface) : surface;
  }
}

class _GlassBorderPainter extends CustomPainter {
  const _GlassBorderPainter({required this.radius, required this.gradient});

  final double radius;
  final LinearGradient gradient;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) return;
    final rect = Offset.zero & size;
    final paint = Paint()
      ..shader = gradient.createShader(rect)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.0;
    canvas.drawRRect(
      RRect.fromRectAndRadius(rect.deflate(0.5), Radius.circular(radius)),
      paint,
    );
  }

  @override
  bool shouldRepaint(_GlassBorderPainter oldDelegate) =>
      radius != oldDelegate.radius || gradient != oldDelegate.gradient;
}
