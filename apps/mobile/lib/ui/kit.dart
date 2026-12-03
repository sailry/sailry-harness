import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import '../l10n/strings.dart';
import 'icons.dart';
import 'theme.dart';
import 'surface.dart';
import 'app_background.dart';
import 'failure_state.dart';
import 'loading.dart';
import 'page_heading.dart';

export 'loading.dart' show LoadingOverlay;

export 'icons.dart' show AppIcon, DisclosureIcon;
export 'empty_state.dart' show EmptyState;
export 'failure_state.dart' show FailureState;
export 'form.dart' show FormBody, SelectField;
export 'host_state.dart' show HostState;
export 'segments.dart' show Segments;
export 'switch.dart' show AppSwitch, SwitchTile;
export 'surface.dart' show Surface;

class RoundButton extends StatelessWidget {
  const RoundButton({
    super.key,
    required this.icon,
    required this.onPressed,
    this.tooltip,
    this.primary = false,
  });
  final String icon;
  final VoidCallback? onPressed;
  final String? tooltip;
  final bool primary;
  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return SizedBox.square(
      dimension: 36,
      child: IconButton.filledTonal(
        padding: EdgeInsets.zero,
        tooltip: tooltip,
        style: IconButton.styleFrom(
          backgroundColor: primary ? colors.primary : colors.surfaceContainer,
          foregroundColor: primary ? colors.onPrimary : colors.onSurfaceVariant,
          disabledForegroundColor: Theme.of(context).disabledColor,
        ),
        onPressed: onPressed,
        icon: AppIcon(icon, size: 18),
      ),
    );
  }
}

class SelectorCard extends StatelessWidget {
  const SelectorCard({
    super.key,
    required this.title,
    this.subtitle,
    this.icon = 'folder',
    this.leading,
    required this.onTap,
  });
  final String title;
  final String? subtitle;
  final String icon;
  final Widget? leading;
  final VoidCallback? onTap;
  @override
  Widget build(BuildContext context) => Surface(
    onTap: onTap,
    padding: const EdgeInsets.all(14),
    child: Row(
      children: [
        Container(
          width: 38,
          height: 38,
          decoration: BoxDecoration(
            color: Theme.of(context).colorScheme.surfaceContainerHigh,
            borderRadius: BorderRadius.circular(12),
          ),
          child: Center(child: leading ?? AppIcon(icon)),
        ),
        const SizedBox(width: 11),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                title,
                style: Theme.of(context).textTheme.titleMedium,
                overflow: TextOverflow.ellipsis,
              ),
              if (subtitle != null) ...[
                const SizedBox(height: 2),
                Row(
                  children: [
                    const AppIcon('branch', size: 14),
                    const SizedBox(width: 5),
                    Flexible(
                      child: Text(
                        subtitle!,
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.onSurfaceVariant,
                        ),
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                  ],
                ),
              ],
            ],
          ),
        ),
        if (onTap != null) ...[
          const SizedBox(width: 8),
          const AppIcon('down', size: 14),
        ],
      ],
    ),
  );
}

class PageFrame extends StatelessWidget {
  const PageFrame({
    super.key,
    required this.title,
    this.child = const SizedBox.shrink(),
    this.sliver,
    this.actions = const [],
    this.scroll = true,
    this.loading = false,
    this.padding = const EdgeInsets.symmetric(horizontal: 20),
    this.bottom,
    this.empty,
    this.failure,
    this.backEnabled = true,
    this.subtitle,
    this.titleAccessory,
    this.onRefresh,
    this.pinned,
  });
  final String title;
  final List<Widget> actions;
  final Widget child;
  final Widget? sliver;
  final bool scroll;
  final bool loading;
  final EdgeInsetsGeometry padding;
  final Widget? bottom;
  final Widget? empty;
  final Widget? failure;
  final bool backEnabled;
  final Widget? subtitle;
  final Widget? titleAccessory;

  /// Enables pull-to-refresh on the page's own scroll view.
  final Future<void> Function()? onRefresh;

  /// Controls held under the heading while the content scrolls beneath
  /// them, such as a list's scope and filters. A failure hides them.
  final Widget? pinned;
  @override
  Widget build(BuildContext context) {
    final physics = onRefresh == null
        ? null
        : const AlwaysScrollableScrollPhysics();
    Widget refreshable(double top, Widget child) => onRefresh == null
        ? child
        : RefreshIndicator(
            edgeOffset: top,
            onRefresh: onRefresh!,
            // The indicator's loose Stack would shrink a SingleChildScrollView
            // to its content and leave the space below it undraggable.
            child: SizedBox.expand(child: child),
          );
    final header = Padding(
      padding: const EdgeInsets.fromLTRB(20, 19, 20, _headerFade),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: PageHeading(
                  title: title,
                  size: 22,
                  enabled: backEnabled,
                  subtitle: subtitle,
                  accessory: titleAccessory,
                ),
              ),
              if (actions.isNotEmpty) const SizedBox(width: 8),
              ...actions.expand((item) => [const SizedBox(width: 4), item]),
            ],
          ),
          if (pinned != null && failure == null) ...[
            const SizedBox(height: 12),
            pinned!,
          ],
        ],
      ),
    );
    final bottomInset = 24 + MediaQuery.paddingOf(context).bottom;
    return Scaffold(
      backgroundColor: Colors.transparent,
      body: SafeArea(
        bottom: false,
        child: Column(
          children: [
            Expanded(
              child: _FadingHeader(
                header: header,
                builder: (top) => LoadingOverlay(
                  loading: loading,
                  child: failure != null && onRefresh != null
                      // Pulling down on a failure retries it in place. The
                      // fixed height suits FailureState's own LayoutBuilder.
                      ? refreshable(
                          top,
                          LayoutBuilder(
                            builder: (context, constraints) =>
                                SingleChildScrollView(
                                  physics: physics,
                                  child: SizedBox(
                                    height: constraints.maxHeight,
                                    child: Padding(
                                      padding: padding.add(
                                        EdgeInsets.only(
                                          top: top,
                                          bottom: bottomInset,
                                        ),
                                      ),
                                      child: failure,
                                    ),
                                  ),
                                ),
                          ),
                        )
                      : failure != null
                      ? Padding(
                          padding: padding.add(
                            EdgeInsets.only(top: top, bottom: bottomInset),
                          ),
                          child: failure,
                        )
                      : empty != null || sliver != null
                      ? refreshable(
                          top,
                          CustomScrollView(
                            physics: physics,
                            keyboardDismissBehavior:
                                ScrollViewKeyboardDismissBehavior.onDrag,
                            slivers: [
                              SliverPadding(
                                padding: padding.add(
                                  EdgeInsets.only(
                                    top: top,
                                    bottom: empty == null ? bottomInset : 0,
                                  ),
                                ),
                                sliver:
                                    sliver ?? SliverToBoxAdapter(child: child),
                              ),
                              if (empty != null)
                                SliverFillRemaining(
                                  hasScrollBody: false,
                                  child: Padding(
                                    padding: padding.add(
                                      EdgeInsets.only(bottom: bottomInset),
                                    ),
                                    child: empty,
                                  ),
                                ),
                            ],
                          ),
                        )
                      : scroll
                      ? refreshable(
                          top,
                          SingleChildScrollView(
                            physics: physics,
                            keyboardDismissBehavior:
                                ScrollViewKeyboardDismissBehavior.onDrag,
                            padding: padding.add(
                              EdgeInsets.only(top: top, bottom: bottomInset),
                            ),
                            child: child,
                          ),
                        )
                      // Pages owning their scroll view start below the header.
                      : Padding(
                          padding: padding.add(EdgeInsets.only(top: top)),
                          child: child,
                        ),
                ),
              ),
            ),
            ?bottom,
          ],
        ),
      ),
    );
  }
}

/// The page header's bottom padding, where its background fades out.
const double _headerFade = 16;

/// Lays the page header over its content with a background that is opaque
/// behind the heading and fades to clear across its bottom padding, so
/// content scrolling up dissolves under the header without showing through
/// a title or subtitle.
class _FadingHeader extends StatefulWidget {
  const _FadingHeader({required this.header, required this.builder});

  final Widget header;

  /// Builds the content with the header height to reserve at rest.
  final Widget Function(double top) builder;

  @override
  State<_FadingHeader> createState() => _FadingHeaderState();
}

class _FadingHeaderState extends State<_FadingHeader> {
  double _height = 76;

  void _measured(Size size) {
    if (mounted && size.height != _height) {
      setState(() => _height = size.height);
    }
  }

  @override
  Widget build(BuildContext context) {
    final background = Theme.of(context).colorScheme.surface;
    return Stack(
      children: [
        Positioned.fill(child: widget.builder(_height)),
        Positioned(
          top: 0,
          left: 0,
          right: 0,
          child: _SizeReporter(
            onSize: _measured,
            child: DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  stops: [
                    0,
                    ((_height - _headerFade) / _height).clamp(0.0, 1.0),
                    1,
                  ],
                  colors: [
                    background,
                    background,
                    background.withValues(alpha: 0),
                  ],
                ),
              ),
              child: widget.header,
            ),
          ),
        ),
      ],
    );
  }
}

/// Reports its child's laid-out size after each layout that changes it.
class _SizeReporter extends SingleChildRenderObjectWidget {
  const _SizeReporter({required this.onSize, required super.child});

  final ValueChanged<Size> onSize;

  @override
  RenderObject createRenderObject(BuildContext context) =>
      _RenderSizeReporter(onSize);

  @override
  void updateRenderObject(
    BuildContext context,
    _RenderSizeReporter renderObject,
  ) => renderObject.onSize = onSize;
}

class _RenderSizeReporter extends RenderProxyBox {
  _RenderSizeReporter(this.onSize);

  ValueChanged<Size> onSize;
  Size? _last;

  @override
  void performLayout() {
    super.performLayout();
    if (size != _last) {
      _last = size;
      final value = size;
      WidgetsBinding.instance.addPostFrameCallback((_) => onSize(value));
    }
  }
}

/// Keep native dialog layout, focus, and dismissal while diffusing the page
/// behind its translucent material. DialogTheme alone cannot add backdrop blur.
Future<T?> showAppDialog<T>({
  required BuildContext context,
  required WidgetBuilder builder,
}) => showDialog<T>(
  context: context,
  barrierColor: const Color(0x52000000),
  builder: (context) => BackdropFilter(
    filter: SailryTheme.glassFilter(context, SurfaceKind.sheet),
    child: builder(context),
  ),
);

Future<T?> showAppSheet<T>(
  BuildContext context,
  String title, {
  required Widget child,
  List<Widget> actions = const [],
  bool scroll = true,
}) => showModalBottomSheet<T>(
  context: context,
  isScrollControlled: true,
  useSafeArea: true,
  isDismissible: true,
  enableDrag: true,
  constraints: const BoxConstraints(maxWidth: 520),
  barrierColor: const Color(0x52000000),
  builder: (sheetContext) => BackdropFilter(
    filter: SailryTheme.sheetBackdrop,
    child: Padding(
      padding: EdgeInsets.fromLTRB(
        12,
        0,
        12,
        12 +
            MediaQuery.paddingOf(sheetContext).bottom +
            MediaQuery.viewInsetsOf(sheetContext).bottom,
      ),
      child: LayoutBuilder(
        builder: (sheetContext, constraints) => Surface(
          kind: SurfaceKind.sheet,
          radius: 28,
          padding: EdgeInsets.zero,
          child: ListTileTheme.merge(
            dense: true,
            minTileHeight: 48,
            minVerticalPadding: 8,
            minLeadingWidth: 20,
            horizontalTitleGap: 10,
            contentPadding: const EdgeInsets.symmetric(horizontal: 8),
            child: ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: constraints.maxHeight * .78,
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 10),
                    child: Center(
                      child: Container(
                        width: 32,
                        height: 4,
                        decoration: BoxDecoration(
                          borderRadius: BorderRadius.circular(2),
                          color: Theme.of(
                            sheetContext,
                          ).colorScheme.onSurfaceVariant.withValues(alpha: .35),
                        ),
                      ),
                    ),
                  ),
                  if (actions.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 20),
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [...actions, const Divider(height: 12)],
                      ),
                    ),
                  Flexible(
                    child: LayoutBuilder(
                      builder: (context, constraints) {
                        final content = FailureViewport(
                          height: (constraints.maxHeight - 24).clamp(
                            0,
                            double.infinity,
                          ),
                          child: Semantics(
                            namesRoute: true,
                            label: title,
                            child: SizedBox(
                              width: double.infinity,
                              child: child,
                            ),
                          ),
                        );
                        const padding = EdgeInsets.fromLTRB(20, 8, 20, 16);
                        return scroll
                            ? SingleChildScrollView(
                                padding: padding,
                                child: content,
                              )
                            : Padding(padding: padding, child: content);
                      },
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    ),
  ),
);

Future<T?> pushPage<T>(BuildContext context, Widget page) => Navigator.of(
  context,
).push<T>(CupertinoPageRoute<T>(builder: (_) => AppBackground(child: page)));

typedef NavigationItem = ({String id, String icon, String label});

class FloatingNavigation extends StatelessWidget {
  const FloatingNavigation({
    super.key,
    required this.items,
    required this.selected,
    required this.onSelected,
  });
  final List<NavigationItem> items;
  final String selected;
  final ValueChanged<String> onSelected;
  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final brand = SailryTheme.brand(context);
    return SafeArea(
      top: false,
      minimum: const EdgeInsets.only(bottom: 23),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 18),
        child: Surface(
          kind: SurfaceKind.navigation,
          radius: 32,
          padding: const EdgeInsets.all(5),
          child: ConstrainedBox(
            constraints: const BoxConstraints(minHeight: 52),
            child: Row(
              spacing: 3,
              children: [
                for (final (index, item) in items.indexed)
                  Expanded(
                    // Each tab names itself under its icon; the selected one
                    // takes the brand color.
                    child: Semantics(
                      selected: selected == item.id,
                      label: hasLocalization(item.label)
                          ? context.tr(item.label)
                          : item.label,
                      excludeSemantics: true,
                      child: TextButton(
                        key: ValueKey('tab-${item.id}'),
                        style: TextButton.styleFrom(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 2,
                            vertical: 5,
                          ),
                          visualDensity: VisualDensity.standard,
                          alignment: Alignment.center,
                          minimumSize: const Size(0, 52),
                          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          backgroundColor: selected == item.id
                              ? brand.selection
                              : Colors.transparent,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.horizontal(
                              left: Radius.circular(index == 0 ? 26 : 18),
                              right: Radius.circular(
                                index == items.length - 1 ? 26 : 18,
                              ),
                            ),
                          ),
                        ),
                        onPressed: () => onSelected(item.id),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          spacing: 2,
                          children: [
                            AppIcon(
                              item.icon,
                              size: 20,
                              color: selected == item.id
                                  ? brand.color
                                  : colors.onSurfaceVariant,
                            ),
                            Text(
                              hasLocalization(item.label)
                                  ? context.tr(item.label)
                                  : item.label,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                fontSize: TypeScale.caption,
                                height: 1.2,
                                fontWeight: selected == item.id
                                    ? FontWeight.w600
                                    : FontWeight.w400,
                                color: selected == item.id
                                    ? brand.color
                                    : colors.onSurfaceVariant,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
