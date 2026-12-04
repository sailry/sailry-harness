import 'dart:async';

import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../runtime/session.dart';
import '../../../ui/kit.dart';
import '../../../ui/toast.dart';
import '../../resources/session_services.dart';
import 'background_data.dart';
import 'children.dart';
import 'presentation.dart';
import 'progress.dart';
import 'status_chips.dart';
import 'status_feed.dart';
import 'glass_chip.dart';
import 'tool_row.dart';
import 'turn_frame.dart';
import '../../../ui/theme.dart';

/// Core activity still running for a conversation, and the background results
/// the Node holds for the user's next message.
class _Activity {
  _Activity(
    HostConnection host,
    Map<String, dynamic> session,
    Map<String, dynamic> view,
    SessionServices services,
  ) {
    final page = object(object(view['snapshot'])['page']);
    final calls = objects(view['calls']);
    final run = objects(page['runs']).where(activeRun).lastOrNull;
    final latest = run == null ? null : turnProgress(calls, run['turn']);
    if (latest != null) {
      final (done, total) = progressCounts(latest);
      if (done < total) progress = latest;
    }
    final records = objects(page['children']);
    for (final value in object(object(view['children'])['sessions']).values) {
      final reference = object(value);
      if (reference['index'] case final int index when index < records.length) {
        if (activeRun(object(records[index]['run']))) {
          children.add((records[index], reference));
        }
      }
    }
    background.addAll(
      objects(page['background']).where(
        (task) =>
            task['state'] == 'running' &&
            object(task['kind'])['kind'] != 'agent',
      ),
    );
    held.addAll(objects(page['background']).where(backgroundHeld));
    ports.addAll(services.sources(running: true));
  }

  Map<String, dynamic>? progress;
  final children = <(Map<String, dynamic>, Map<String, dynamic>)>[];
  final background = <Map<String, dynamic>>[];
  final held = <Map<String, dynamic>>[];
  final ports = <Map<String, dynamic>>[];

  bool get isEmpty =>
      progress == null &&
      children.isEmpty &&
      background.isEmpty &&
      held.isEmpty &&
      ports.isEmpty;
}

/// One row of chips above the composer; activity chips open the grouped
/// activity sheet.
class ActivityStrip extends StatefulWidget {
  const ActivityStrip({
    super.key,
    required this.host,
    required this.session,
    required this.updates,
    this.queue,
    this.onOpenChild,
  });

  final HostConnection host;
  final Map<String, dynamic> session;
  final ValueListenable<Map<String, dynamic>> updates;

  /// The queue chip leads the same row.
  final Widget? queue;
  final ValueChanged<Map<String, dynamic>>? onOpenChild;

  @override
  State<ActivityStrip> createState() => _ActivityStripState();
}

class _ActivityStripState extends State<ActivityStrip> {
  late SessionServices _services = SessionServices(
    widget.host,
    widget.session['id'] as String,
  );
  late StatusFeed _status = StatusFeed(widget.host, widget.session);
  late Listenable _changes = _mergeChanges();

  Listenable _mergeChanges() =>
      Listenable.merge([widget.host, widget.updates, _services, _status]);

  bool _startedWatches = false;
  Animation<double>? _routeAnimation;

  @override
  void initState() {
    super.initState();
    widget.host.addListener(_resume);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_startedWatches) return;
    final route = ModalRoute.of(context);
    final animation = route?.animation;
    if (animation == null ||
        (animation.isCompleted && route?.offstage != true)) {
      _startWatches();
      return;
    }
    if (!identical(animation, _routeAnimation)) {
      _routeAnimation?.removeStatusListener(_onRouteAnimation);
      _routeAnimation = animation;
      animation.addStatusListener(_onRouteAnimation);
      if (animation.isCompleted) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted || _startedWatches) return;
          if (route?.offstage != true && animation.isCompleted) {
            _onRouteAnimation(animation.status);
          }
        });
      }
    }
  }

  void _onRouteAnimation(AnimationStatus status) {
    if (!status.isCompleted || !mounted) return;
    _routeAnimation?.removeStatusListener(_onRouteAnimation);
    _routeAnimation = null;
    _startWatches();
  }

  void _startWatches() {
    if (_startedWatches) return;
    _startedWatches = true;
    unawaited(_services.watch());
    unawaited(_status.watch());
  }

  @override
  void didUpdateWidget(covariant ActivityStrip oldWidget) {
    super.didUpdateWidget(oldWidget);
    var listenablesChanged =
        !identical(oldWidget.host, widget.host) ||
        !identical(oldWidget.updates, widget.updates);
    if (!identical(oldWidget.host, widget.host)) {
      oldWidget.host.removeListener(_resume);
      widget.host.addListener(_resume);
    }
    if (!identical(_services.host, widget.host) ||
        _services.session != widget.session['id']) {
      _services.dispose();
      _services = SessionServices(widget.host, widget.session['id'] as String);
      listenablesChanged = true;
      if (_startedWatches) unawaited(_services.watch());
    }
    final status = _status.rebind(widget.host, widget.session);
    if (!identical(status, _status)) {
      _status = status;
      listenablesChanged = true;
      if (_startedWatches) unawaited(_status.watch());
    }
    if (listenablesChanged) {
      _changes = _mergeChanges();
    }
  }

  // A failed subscription resumes once the host is connected again.
  void _resume() {
    if (_startedWatches && widget.host.connected) {
      unawaited(_services.watch());
      unawaited(_status.watch());
    }
  }

  @override
  void dispose() {
    _routeAnimation?.removeStatusListener(_onRouteAnimation);
    _routeAnimation = null;
    widget.host.removeListener(_resume);
    _services.dispose();
    _status.dispose();
    super.dispose();
  }

  _Activity _activity() =>
      _Activity(widget.host, widget.session, widget.updates.value, _services);

  void _open() => showAppSheet(
    context,
    context.tr('tasks'),
    child: ListenableBuilder(
      listenable: _changes,
      builder: (_, _) => _ActivitySheet(
        activity: _activity(),
        host: widget.host,
        page: context,
        onOpenChild: widget.onOpenChild,
      ),
    ),
  );

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: _changes,
    builder: (context, _) {
      final activity = _activity();
      if (activity.isEmpty && _status.entries.isEmpty && widget.queue == null) {
        return const SizedBox.shrink();
      }
      final progress = activity.progress;
      final ports = activity.ports;
      return ComposerChipRow(
        children: [
          ?widget.queue,
          if (_status.entries.isNotEmpty) StatusChips(feed: _status),
          if (progress != null)
            _Chip(
              label: context.tr('activityProgress'),
              compact: true,
              icon: 'task',
              running: true,
              value:
                  '${progressCounts(progress).$1}/${progressCounts(progress).$2}',
              onPressed: _open,
            ),
          if (activity.children.isNotEmpty)
            _Chip(
              icon: 'bot',
              running: true,
              label: context.tr('conversationChild'),
              value: '${activity.children.length}',
              onPressed: _open,
            ),
          if (activity.background.isNotEmpty || activity.held.isNotEmpty)
            _Chip(
              icon: 'clock',
              running: activity.background.isNotEmpty,
              label: context.tr('activityBackground'),
              value: '${activity.background.length + activity.held.length}',
              onPressed: _open,
            ),
          if (ports.isNotEmpty)
            _Chip(
              icon: 'globe',
              label: context.tr('activityPorts'),
              compact: true,
              value: [
                ':${object(ports.first['service'])['port']}',
                if (ports.length > 1) '+${ports.length - 1}',
              ].join(' '),
              onPressed: _open,
            ),
        ],
      );
    },
  );
}

class _Chip extends StatelessWidget {
  const _Chip({
    required this.label,
    required this.value,
    required this.onPressed,
    required this.icon,
    this.running = false,
    this.compact = false,
  });

  /// Compact chips show only their value; the label stays accessible.
  final bool compact;
  final String label;
  final String value;
  final VoidCallback onPressed;
  final String icon;
  final bool running;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final chip = GlassChip(
      onTap: onPressed,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        spacing: 6,
        children: [
          AppIcon(
            icon,
            size: 15,
            color: running ? colors.onSurface : colors.onSurfaceVariant,
          ),
          if (!compact) Text(label),
          Text(value, style: TextStyle(color: colors.onSurface)),
        ],
      ),
    );
    return compact ? Semantics(label: label, child: chip) : chip;
  }
}

class _ActivitySheet extends StatelessWidget {
  const _ActivitySheet({
    required this.activity,
    required this.host,
    required this.page,
    this.onOpenChild,
  });

  final _Activity activity;
  final HostConnection host;

  /// The conversation page, which outlives this sheet for navigation.
  final BuildContext page;
  final ValueChanged<Map<String, dynamic>>? onOpenChild;

  Future<void> _service(Map<String, dynamic> source) async {
    try {
      await openService(page, host, source);
    } catch (error) {
      if (page.mounted) {
        showToast(page, failureLabel(error, translate: page.tr));
      }
    }
  }

  // Leaves the sheet before navigating from the conversation page.
  void _leave(BuildContext context, VoidCallback action) {
    Navigator.pop(context);
    action();
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final progress = activity.progress;
    Widget group(String key) => Padding(
      padding: const EdgeInsets.only(top: 12, bottom: 2),
      child: Text(
        context.tr(key),
        style: TextStyle(
          fontSize: TypeScale.secondary,
          color: colors.onSurfaceVariant.withValues(alpha: .65),
        ),
      ),
    );
    Widget action(String key, VoidCallback? onPressed, {Color? color}) =>
        TextButton(
          onPressed: onPressed,
          style: TextButton.styleFrom(
            foregroundColor: color ?? colors.onSurface,
            minimumSize: const Size(0, 32),
            padding: const EdgeInsets.symmetric(horizontal: 8),
            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
            visualDensity: VisualDensity.compact,
          ),
          child: Text(context.tr(key)),
        );
    if (activity.isEmpty) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 24),
        child: EmptyState(icon: 'task', message: context.tr('resourceEmpty')),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (progress != null) ...[
          group('activityProgress'),
          TaskProgress(progress: progress),
        ],
        if (activity.children.isNotEmpty) ...[
          group('conversationChild'),
          for (final (child, reference) in activity.children)
            ToolRow(
              leading: (_) =>
                  childPortrait(host, child, running: host.connected),
              label: text(child['name'], context.tr('conversationChild')),
              running: true,
              action: AppIcon(
                'chevron',
                size: 12,
                color: colors.onSurfaceVariant,
              ),
              onTap: onOpenChild == null
                  ? null
                  : () => _leave(context, () => onOpenChild!(reference)),
            ),
        ],
        if (activity.background.isNotEmpty || activity.held.isNotEmpty) ...[
          group('activityBackground'),
          for (final task in activity.background)
            ToolRow(icon: 'clock', label: text(task['title']), running: true),
          for (final task in activity.held)
            ToolRow(
              icon: object(task['kind'])['kind'] == 'agent' ? 'bot' : 'clock',
              label: text(task['title']),
              detail: backgroundHoldText(task, context.tr),
              tone: RowTone.pending,
            ),
        ],
        if (activity.ports.isNotEmpty) ...[
          group('activityPorts'),
          for (final source in activity.ports)
            ToolRow(
              icon: 'globe',
              label: '${object(source['service'])['port']}',
              detail: text(object(source['service'])['url']),
              action: action(
                'resourceServiceOpen',
                host.connected
                    ? () => _leave(context, () => _service(source))
                    : null,
              ),
            ),
        ],
      ],
    );
  }
}
