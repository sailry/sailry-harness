import 'package:flutter/material.dart';
import 'package:flutter_slidable/flutter_slidable.dart';
import 'theme.dart';

/// Wraps a list row with the standard right-side swipe action drawer.
class SwipeRow extends StatelessWidget {
  const SwipeRow({
    super.key,
    required this.slidableKey,
    required this.actions,
    required this.child,
    this.extentRatio,
  });

  final Key slidableKey;
  final List<Widget> actions;
  final Widget child;
  final double? extentRatio;

  @override
  Widget build(BuildContext context) {
    if (actions.isEmpty) return child;
    return Slidable(
      key: slidableKey,
      endActionPane: ActionPane(
        motion: const DrawerMotion(),
        extentRatio: extentRatio ?? (actions.length == 1 ? 0.24 : 0.44),
        children: actions,
      ),
      child: child,
    );
  }
}

/// An action revealed by swiping a row: a rounded tile standing apart from
/// the row and from its neighbor, rather than SlidableAction's flush block.
/// A null [onPressed] shows it dimmed and inert.
class SwipeAction extends StatelessWidget {
  const SwipeAction({
    super.key,
    required this.icon,
    required this.label,
    required this.color,
    required this.foreground,
    required this.onPressed,
  });

  final IconData icon;
  final String label;
  final Color color;
  final Color foreground;
  final SlidableActionCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final enabled = onPressed != null;
    return Expanded(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(8, 6, 0, 6),
        child: Opacity(
          opacity: enabled ? 1 : .5,
          child: Material(
            color: color,
            borderRadius: BorderRadius.circular(14),
            clipBehavior: Clip.antiAlias,
            child: InkWell(
              borderRadius: BorderRadius.circular(14),
              onTap: !enabled
                  ? null
                  : () {
                      onPressed?.call(context);
                      Slidable.of(context)?.close();
                    },
              child: Center(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  spacing: 4,
                  children: [
                    Icon(icon, size: 20, color: foreground),
                    Text(
                      label,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: TypeScale.caption,
                        color: foreground,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
