import 'package:flutter/material.dart';

import '../../ui/theme.dart';

/// A borderless two-line list row: title and time, then preview and status.
class TaskRow extends StatelessWidget {
  const TaskRow({
    super.key,
    required this.icon,
    required this.title,
    required this.preview,
    required this.status,
    required this.onTap,
    this.onLongPress,
    this.tone,
    this.time,
    this.dim = false,
    this.divider = true,
    this.circularIcon = false,
  });

  final Widget icon;
  final String title;
  final String preview;

  /// Accessible name of [tone]'s dot.
  final String status;

  /// Absent when the row has no status worth showing.
  final StatusTone? tone;
  final String? time;

  /// Read rows without a status recede behind active ones.
  final bool dim;
  final bool divider;
  final bool circularIcon;
  final VoidCallback onTap;
  final VoidCallback? onLongPress;

  static const _avatar = 46.0;
  static const _gap = 12.0;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final accent = tone == null
        ? null
        : SailryTheme.statusColor(context, tone!);
    return InkWell(
      onTap: onTap,
      onLongPress: onLongPress,
      child: Stack(
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 11),
            child: Row(
              children: [
                if (circularIcon)
                  SizedBox(width: _avatar, height: _avatar, child: icon)
                else
                  Container(
                    width: _avatar,
                    height: _avatar,
                    decoration: BoxDecoration(
                      color: colors.surfaceContainerHigh,
                      borderRadius: BorderRadius.circular(14),
                    ),
                    alignment: Alignment.center,
                    child: icon,
                  ),
                const SizedBox(width: _gap),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              title,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                fontSize: TypeScale.body,
                                fontWeight: dim
                                    ? FontWeight.w500
                                    : FontWeight.w600,
                                color: dim
                                    ? colors.onSurface.withValues(alpha: .88)
                                    : colors.onSurface,
                              ),
                            ),
                          ),
                          if (time != null) ...[
                            const SizedBox(width: 8),
                            Text(
                              time!,
                              style: TextStyle(
                                fontSize: TypeScale.secondary,
                                fontFeatures: const [
                                  FontFeature.tabularFigures(),
                                ],
                                color:
                                    accent ??
                                    colors.onSurfaceVariant.withValues(
                                      alpha: dim ? .65 : 1,
                                    ),
                              ),
                            ),
                          ],
                        ],
                      ),
                      const SizedBox(height: 4),
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              preview,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                fontSize: TypeScale.secondary,
                                color: colors.onSurfaceVariant,
                              ),
                            ),
                          ),
                          if (accent != null) ...[
                            const SizedBox(width: 8),
                            Semantics(
                              label: status,
                              child: PulseDot(
                                key: const ValueKey('task-status-dot'),
                                color: accent,
                                pulse: tone == StatusTone.running,
                              ),
                            ),
                          ],
                        ],
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          if (divider)
            Positioned(
              left: _avatar + _gap,
              right: 0,
              bottom: 0,
              // Half a point and stronger than outlineVariant: a device
              // hairline in that tone vanishes between rows.
              child: Container(
                height: .5,
                color: colors.onSurface.withValues(alpha: .12),
              ),
            ),
        ],
      ),
    );
  }
}

/// Status dot that breathes while [pulse] holds and animations are enabled.
class PulseDot extends StatefulWidget {
  const PulseDot({super.key, required this.color, required this.pulse});
  final Color color;
  final bool pulse;

  @override
  State<PulseDot> createState() => _PulseDotState();
}

class _PulseDotState extends State<PulseDot>
    with SingleTickerProviderStateMixin {
  late final _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1100),
    lowerBound: .4,
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _animate();
  }

  @override
  void didUpdateWidget(PulseDot oldWidget) {
    super.didUpdateWidget(oldWidget);
    _animate();
  }

  void _animate() {
    final animate = widget.pulse && !MediaQuery.disableAnimationsOf(context);
    if (animate && !_controller.isAnimating) {
      _controller.repeat(reverse: true);
    } else if (!animate) {
      _controller.value = _controller.upperBound;
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  // The boundary keeps each pulse frame from repainting the list. Rows use
  // plain fills: backdrop blur here would be recomputed during page slides.
  Widget build(BuildContext context) => RepaintBoundary(
    child: FadeTransition(
      opacity: _controller,
      child: Container(
        width: 9,
        height: 9,
        decoration: BoxDecoration(shape: BoxShape.circle, color: widget.color),
      ),
    ),
  );
}
